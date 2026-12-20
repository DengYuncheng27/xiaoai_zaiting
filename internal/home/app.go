// Package home wires the LAN remote to its accounts and room players.
package home

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"zaiting/internal/diagnostic"
	"zaiting/internal/media"
	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/output"
	"zaiting/internal/player"
	"zaiting/internal/store"
	"zaiting/internal/xiaomi"
)

type Config struct {
	MiPlay         *media.MiPlay
	Dir, Origin    string
	Demo, PairOnly bool
	Mi             *xiaomi.Client
}
type speaker struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Hardware string `json:"hardware"`
	Device   string `json:"device"`
	Voice    bool   `json:"voice"`
}
type App struct {
	// Group changes must exclude individual commands and automatic advances.
	// Never hold mu over network I/O.
	routing     sync.RWMutex
	group       *playGroup
	calibration *calibration
	readings    readingCache
	wordLyrics  readingCache // independent limits so slow community reads cannot block platform lyrics
	browsers    media.Browsers
	linkMu      sync.Mutex // serializes publishing a local clip with disabling guest access
	saves       songSaves
	preparing   chan struct{}
	cfg         Config
	members     accounts
	identities  identityStore
	verifyHost  string
	lib         music.Library
	services    *music.Services
	mi          *xiaomi.Manager
	mu          sync.RWMutex
	devices     deviceSettings
	speakers    []speaker
	desktops    []speaker
	outputs     *output.Hub
	players     map[string]*player.Room
	makeDevice  func(speaker) player.Device
	streams     http.Handler
	voice       map[string]string
	host        string
}

func New(c Config) (*App, error) {
	a := &App{preparing: make(chan struct{}, 2), cfg: c, players: map[string]*player.Room{}}
	if c.Origin != "" {
		u, err := url.Parse(c.Origin)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, errors.New("访问地址需要包含协议和端口，不带末尾斜杠")
		}
		a.host = u.Host
	}
	if !c.Demo {
		if c.Origin == "" || c.Dir == "" {
			return nil, errors.New("家庭模式需要指定 -origin 和 -data")
		}
		if err := os.MkdirAll(c.Dir, 0700); err != nil {
			return nil, err
		}
	}
	if err := a.members.open(c.Dir, c.Demo); err != nil {
		return nil, err
	}
	if err := a.loadDevices(); err != nil {
		return nil, err
	}
	if c.Demo {
		a.lib = music.NewDemoLibrary()
		a.speakers = []speaker{
			{ID: "living", Name: "客厅", Hardware: "QH2P"},
			{ID: "study", Name: "书房", Hardware: "OH2P"},
		}
		for i, d := range a.speakers {
			p, err := player.Open(a.lib, nil, "")
			if err != nil {
				return nil, err
			}
			a.players[d.ID] = p
			source := "daily"
			if i == 1 {
				source = "liked"
			}
			ctx := context.Background()
			if err := p.Do(ctx, "demo", player.Action{Kind: "start", Source: source}); err != nil {
				return nil, err
			}
			_ = p.Do(ctx, "demo", player.Action{Kind: "pause"})
			_ = p.Do(ctx, "demo", player.Action{Kind: "seek", Value: 48000})
		}
		return a, nil
	}
	if err := a.openMusic(); err != nil {
		return nil, err
	}
	var err error
	if c.Mi == nil {
		c.Mi = xiaomi.NewClient(xiaomi.DefaultEndpoints)
	}
	a.mi, err = xiaomi.NewManager(c.Mi, filepath.Join(c.Dir, "xiaomi.json"), a.discover, slog.Default())
	if err != nil {
		return nil, err
	}
	if err := store.Load(filepath.Join(c.Dir, "speakers.json"), &a.speakers); err != nil {
		return nil, err
	}
	if !c.PairOnly && c.MiPlay != nil {
		a.outputs = c.MiPlay.Outputs
	}
	return a, nil
}

// Attach installs the physical player factory. Pair-only builds cannot play.
func (a *App) Attach(factory func(id, hardware string) player.Device, streams http.Handler) error {
	if a.cfg.PairOnly || a.cfg.Demo {
		return errors.New("此模式不支持真实播放")
	}
	a.makeDevice = func(d speaker) player.Device { return factory(d.Device, d.Hardware) }
	a.streams = streams
	for _, d := range a.outputs.List() {
		p, err := a.openOutput(d.ID)
		if err != nil {
			return err
		}
		a.outputs.RestoreLevel(d.ID, p.Status().Volume)
		a.players[d.ID] = p
		a.desktops = append(a.desktops, desktop(d))
	}
	for _, d := range a.speakers {
		if err := a.openRoom(d); err != nil {
			return err
		}
	}
	return nil
}
func (a *App) Xiaomi() *xiaomi.Manager { return a.mi }

// MusicBinding identifies the local login that supplied an in-memory clip.
func (a *App) MusicBinding(it player.Item) int64 {
	name, _, err := music.SplitID(it.Song.ID)
	if err != nil || a.services == nil {
		return 0
	}
	if p := a.services.For(it.Owner).Provider(name); p != nil {
		if account := p.Account(); account.Linked && !account.Expired {
			return account.LinkedMS
		}
	}
	return 0
}
func (a *App) Resolve(ctx context.Context, it player.Item) (string, error) {
	if a.services == nil {
		return "", online.ErrNotSigned
	}
	return a.services.For(it.Owner).ResolveBound(ctx, it.Song, it.LinkedMS)
}
func (a *App) openRoom(d speaker) error {
	if a.makeDevice == nil || a.players[d.ID] != nil {
		return nil
	}
	device := a.makeDevice(d)
	if a.cfg.MiPlay.HasSender() {
		device = a.cfg.MiPlay.Solo(d.ID, a.Resolve, a.MusicBinding, device)
	}
	p, err := player.Open(a.lib, device, filepath.Join(a.cfg.Dir, "room-"+d.ID+".json"))
	if err != nil {
		return err
	}
	a.players[d.ID] = p
	return nil
}
func (a *App) discover(_ context.Context, devices []xiaomi.Device) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.members.adminID() == "" {
		return errDenied
	}
	// A partial Xiaomi list must not turn voice back on when a device
	// returns. Keep only local hashed IDs, never names or conversations.
	off := map[string]bool{}
	file := filepath.Join(a.cfg.Dir, "voice-off.json")
	if err := store.Load(file, &off); err != nil || off == nil {
		return errors.New("无法读取小爱点歌设置")
	}
	changed := false
	for _, old := range a.speakers {
		if disabled := !old.Voice; off[old.ID] != disabled {
			if old.Voice {
				delete(off, old.ID)
			} else {
				off[old.ID] = true
			}
			changed = true
		}
	}
	if changed {
		if err := store.Save(file, off); err != nil {
			return err
		}
	}
	var next []speaker
	for _, v := range devices {
		if v.DeviceID == "" || v.Hardware == "" || slices.ContainsFunc(next, func(d speaker) bool { return d.Device == v.DeviceID }) {
			continue
		}
		name := strings.TrimSpace(v.Alias)
		if name == "" {
			name = v.Name
		}
		if name == "" {
			name = v.Hardware
		}
		d := speaker{ID: fmt.Sprintf("%x", sha256.Sum256([]byte(v.DeviceID)))[:16], Device: v.DeviceID, Name: name, Hardware: v.Hardware}
		d.Voice = !off[d.ID]
		for _, was := range a.speakers {
			if was.Device == d.Device {
				d.Voice = was.Voice
				break
			}
		}
		if err := a.openRoom(d); err != nil {
			return err
		}
		next = append(next, d)
	}
	return a.writeSpeakers(next)
}
func (a *App) writeSpeakers(ds []speaker) error {
	if err := store.Save(filepath.Join(a.cfg.Dir, "speakers.json"), ds); err != nil {
		return errors.New("无法保存音箱设置")
	}
	a.speakers = ds
	return nil
}
func (a *App) room(id string) *player.Room {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.group != nil && a.group.id == id {
		return a.group.room
	}
	if a.removed(id) {
		return nil
	}
	if a.outputs.Visible(id) {
		return a.players[id]
	}
	for _, d := range a.speakers {
		if d.ID == id {
			return a.players[id]
		}
	}
	return nil
}
func (a *App) Save() {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, p := range a.players {
		p.Save()
	}
}

type view struct {
	FixedVolume bool                     `json:"fixedVolume,omitempty"`
	Bus         string                   `json:"bus,omitempty"`
	Mirror      string                   `json:"mirror,omitempty"`
	Offset      int                      `json:"offset,omitempty"`
	Computer    string                   `json:"computer,omitempty"`
	Output      string                   `json:"output,omitempty"`
	Offline     bool                     `json:"offline,omitempty"`
	ID          string                   `json:"id"`
	Name        string                   `json:"name"`
	Hardware    string                   `json:"hardware"`
	Voice       bool                     `json:"voice"`
	Listening   string                   `json:"listening,omitempty"`
	LatestVoice *diagnostic.VoiceSummary `json:"latestVoice,omitempty"`
	Player      player.Status            `json:"player"`
}
type object = map[string]any

func (a *App) state(u profile) object {
	res := object{"setup": a.members.first(), "demo": a.cfg.Demo, "pairOnly": a.cfg.PairOnly}
	if u.ID == "" {
		return res
	}
	res["user"] = u
	if u.ID == guestID {
		res["guest"] = true
	}
	if u.Admin {
		res["members"] = a.members.profiles()
		if !a.cfg.Demo && !a.cfg.PairOnly {
			res["guestAccess"] = a.members.guestsAllowed()
		}
	}
	if a.cfg.Demo {
		res["music"] = online.NeteaseAccount{Linked: true, Name: "示例曲库"}
		res["mi"] = true
	} else {
		if !a.cfg.PairOnly {
			a.identities.populate(res, u)
		}
		services := a.services.For(u.actor())
		account := a.identities.library(musicIdentity(u.actor())).cloud.Account()
		showName := u.Admin || musicIdentity(u.actor()) != homeID
		if !showName {
			account.Name = ""
		}
		res["music"] = account // Legacy NetEase clients
		res["platforms"] = services.Connections(showName)
		res["preferred"] = services.Preferred()
		res["defaultProvider"] = services.Default()
		m := a.mi.Status()
		res["mi"] = m.Linked && !m.RelinkRequired
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	res["deviceChoice"] = a.devices.Choices[u.deviceKey()]
	if u.Admin {
		res["removedDevices"] = maps.Clone(a.devices.Removed)
	}
	out := []view{}
	for _, d := range a.speakers {
		if a.removed(d.ID) {
			continue
		}
		v := view{ID: d.ID, Name: a.speakerName(d), Hardware: d.Hardware, Voice: d.Voice}
		if d.Voice {
			v.Listening = a.voice[d.ID]
		}
		if p := a.players[d.ID]; p != nil {
			v.Player = p.Status()
			v.LatestVoice = p.LatestVoice()
			v.Player.Current.Owner = u.displayOwner(v.Player.Current.Owner)
		}
		out = append(out, v)
	}
	groupable := 0
	if a.cfg.Demo || a.cfg.MiPlay.HasSender() {
		groupable = len(out)
	}
	if a.outputs != nil {
		res["outputManagement"] = true
		n := 0
		for _, d := range a.outputs.Inventory() {
			if !d.Added && !a.removed(d.ID) {
				n++
			}
		}
		res["discovered"] = n
	}
	for _, d := range a.outputs.List() {
		if a.removed(d.ID) {
			continue
		}
		v := view{ID: d.ID, Name: d.Name, Hardware: desktop(d).Hardware, Output: d.Kind, Offline: !d.Online,
			Bus: d.Bus, Mirror: d.Mirror, Offset: d.Offset, Computer: d.Computer, FixedVolume: d.FixedVolume}
		if !d.Standalone() {
			groupable++
		}
		if p := a.players[d.ID]; p != nil {
			v.Player = p.Status()
			v.Player.Volume = d.Level
			v.Player.Current.Owner = u.displayOwner(v.Player.Current.Owner)
		}
		out = append(out, v)
	}
	res["rooms"] = out
	if a.canGroup() && (groupable > 1 || a.group != nil) {
		res["multiroom"] = true
	}
	if a.group != nil {
		res["group"] = a.group.view(u)
	}
	return res
}
