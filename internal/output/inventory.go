package output

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"zaiting/internal/store"
)

// Endpoint metadata is supplied only inside the mutually authenticated
// channel. The computer keeps the OS device UID and network target private.
type Endpoint struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Bus         string `json:"bus"`
	Mirror      string `json:"mirror,omitempty"`
	Primary     bool   `json:"primary,omitempty"`
	FixedVolume bool   `json:"fixedVolume,omitempty"`
}
type registration struct {
	ID, Parent, Name, Alias, Kind, Bus, Mirror string
	Hidden, Added, Root, FixedVolume           bool
	Offset, Level                              int
}
type Edit struct {
	ID     string  `json:"id"`
	Alias  *string `json:"alias"`
	Hidden *bool   `json:"hidden"`
	Offset *int    `json:"offset"`
	Add    bool    `json:"add"`
}

var endpointKey = regexp.MustCompile(`^[0-9a-f]{32}$`)
var mirrorKey = regexp.MustCompile(`^[0-9a-f]{16}$`)
var ErrNotFound = errors.New("没有找到这个播放设备，请重新选择")
var ErrSettings = errors.New("设备名称或校准值不正确")
var ErrStorage = errors.New("设备设置未保存，请检查家庭服务的数据目录")
var buses = []string{"builtin", "usb", "hdmi", "bluetooth", "headphones", "audio", "airplay", "dlna"}

func (h *Hub) get(id string) *device {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.byID[id]
}
func (h *Hub) legacy(id string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.byID[id] != nil && !h.byID[id].item.Root
}

func network(bus string) bool { return bus == "airplay" || bus == "dlna" }

func (d Info) Standalone() bool { return network(d.Bus) }

func (h *Hub) Standalone(id string) bool {
	if h == nil {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	d := h.byID[id]
	return d != nil && network(d.item.Bus)
}

// Before the first catalog upgrade only individual room files kept volume.
func (h *Hub) RestoreLevel(id string, level int) {
	if level < 0 || level > 100 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if d := h.byID[id]; d != nil && d.config != nil && !d.restored {
		d.level.Store(int32(level))
		d.restored = true
	}
}

func (h *Hub) Visible(id string) bool {
	if h == nil {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	d := h.byID[id]
	return d != nil && d.item.Added && !d.item.Hidden && !d.item.Root
}
func (h *Hub) HasPairs() bool {
	if h == nil {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.pairs) > 0
}
func (h *Hub) List() []Info      { return h.list(false) }
func (h *Hub) Inventory() []Info { return h.list(true) }
func (h *Hub) list(all bool) []Info {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	list := make([]Info, 0, len(h.order))
	for _, id := range h.order {
		d := h.byID[id]
		r := d.item
		online := d.live.Load() != nil
		if r.Root || !all && (!r.Added || r.Hidden) || !r.Added && !online {
			continue
		}
		name := r.Name
		if r.Alias != "" {
			name = r.Alias
		}
		parent := ""
		if root := h.byID[r.Parent]; root != nil && root.item.Root {
			parent = root.item.Name
		}
		list = append(list, Info{ID: id, Name: name, Kind: r.Kind, Bus: r.Bus, Computer: parent, Alias: r.Alias,
			Online: online, Level: int(d.level.Load()), Offset: int(d.offset.Load()), Hidden: r.Hidden, Added: r.Added,
			Mirror: r.Mirror, FixedVolume: r.FixedVolume})
	}
	return list
}

func cleanName(name string) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 64 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (h *Hub) register(parent string, ep Endpoint) *device {
	if !endpointKey.MatchString(ep.Key) || !cleanName(ep.Name) || !slices.Contains(buses, ep.Bus) || ep.Mirror != "" && (!network(ep.Bus) || !mirrorKey.MatchString(ep.Mirror)) {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	root := h.byID[parent]
	if root == nil || root.config == nil {
		return nil
	}
	if ep.Primary {
		if root.item.Root || network(ep.Bus) {
			return nil
		}
		root.item.Bus = ep.Bus
		return root
	}
	id := fmt.Sprintf("out-%x", sha256.Sum256([]byte(parent+"/"+ep.Key)))[:28]
	d := h.byID[id]
	if d == nil {
		// An installed computer has a bounded number of audio destinations.
		// Recycle old unclaimed entries after unplugging; pinned IDs never move.
		n := 0
		var unused string
		for _, known := range h.order {
			v := h.byID[known]
			if v.item.Parent != parent {
				continue
			}
			n++
			if unused == "" && !v.item.Added && v.live.Load() == nil {
				unused = known
			}
		}
		if n >= 48 {
			if unused == "" {
				return nil
			}
			delete(h.byID, unused)
			h.order = slices.DeleteFunc(h.order, func(k string) bool { return k == unused })
		}
		d = &device{item: registration{ID: id, Parent: parent, Kind: root.item.Kind}}
		if network(ep.Bus) {
			d.item.Kind = ep.Bus
		}
		d.level.Store(20)
		h.byID[id] = d
		h.order = append(h.order, id)
	}
	if d.item.Parent != parent || network(ep.Bus) != network(d.item.Kind) || network(ep.Bus) && ep.Bus != d.item.Kind {
		return nil
	}
	d.item.Name = ep.Name
	d.item.Bus = ep.Bus
	d.item.FixedVolume = ep.FixedVolume && ep.Bus == "dlna"
	if ep.Mirror != "" {
		d.item.Mirror = ep.Mirror
	}
	return d
}

func (h *Hub) restore() error {
	var list []registration
	if err := store.Load(filepath.Join(h.dir, "output-settings.json"), &list); err != nil {
		return ErrStorage
	}
	for _, r := range list {
		if !validID.MatchString(r.ID) || !r.Added || r.Root || r.Level < 0 || r.Level > 100 || r.Offset < -1000 || r.Offset > 1000 || !cleanName(r.Name) || r.Alias != "" && !cleanName(r.Alias) {
			return ErrStorage
		}
		d := h.byID[r.ID]
		if r.Parent != "" {
			root := h.byID[r.Parent]
			if root == nil || root.config == nil {
				continue
			}
			if d != nil || !slices.Contains(buses, r.Bus) {
				return ErrStorage
			}
			r.Kind = root.item.Kind
			if network(r.Bus) {
				r.Kind = r.Bus
			}
			d = &device{}
			h.byID[r.ID] = d
			h.order = append(h.order, r.ID)
		} else {
			if d == nil || d.item.Root {
				continue
			}
			r.Kind = d.item.Kind
			r.Name = d.item.Name
		}
		d.item = r
		d.restored = true
		d.offset.Store(int32(r.Offset))
		d.level.Store(int32(r.Level))
	}
	return nil
}

// Caller holds mu. A discovery alone must never persist a private device.
func (h *Hub) save() error {
	if h.dir == "" {
		return nil
	}
	list := make([]registration, 0, len(h.order))
	for _, id := range h.order {
		d := h.byID[id]
		r := d.item
		if !r.Added || r.Root {
			continue
		}
		r.Level = int(d.level.Load())
		list = append(list, r)
	}
	if store.Save(filepath.Join(h.dir, "output-settings.json"), list) != nil {
		return ErrStorage
	}
	return nil
}
func (h *Hub) Change(ctx context.Context, edit Edit) error {
	h.mu.Lock()
	d := h.byID[edit.ID]
	if d == nil || d.item.Root || !d.item.Added && (!edit.Add || d.live.Load() == nil) {
		h.mu.Unlock()
		return ErrNotFound
	}
	old := d.item
	next := old
	if edit.Add {
		next.Added = true
		next.Hidden = false
	}
	if edit.Alias != nil {
		alias := strings.TrimSpace(*edit.Alias)
		if alias != "" && (!cleanName(alias) || utf8.RuneCountInString(alias) > 40) {
			h.mu.Unlock()
			return ErrSettings
		}
		next.Alias = alias
	}
	if edit.Hidden != nil {
		next.Hidden = *edit.Hidden
	}
	if edit.Offset != nil {
		if network(next.Bus) || *edit.Offset < -1000 || *edit.Offset > 1000 {
			h.mu.Unlock()
			return ErrSettings
		}
		next.Offset = *edit.Offset
	}
	d.item = next
	if err := h.save(); err != nil {
		d.item = old
		h.mu.Unlock()
		return err
	}
	d.offset.Store(int32(next.Offset))
	h.mu.Unlock()
	if edit.Offset != nil {
		// Apply without restarting the stream. If the renderer is busy the
		// next heartbeat picks up the new offset within one second.
		l := d.live.Load()
		if l != nil && l.mu.TryLock() {
			defer l.mu.Unlock()
			if !l.epoch.IsZero() && l.stream != "" && ctx.Err() == nil {
				c, cancel := context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
				if err := l.sync(c, d, int(d.level.Load())); err != nil {
					l.Close()
				}
			}
		}
	}
	return nil
}

// Provision a new computer without selecting or trusting any of its outputs
// automatically. Its owner receives the per-computer config once.
func (h *Hub) PairComputer(name, kind string) (Pair, error) {
	name = strings.TrimSpace(name)
	if !cleanName(name) || utf8.RuneCountInString(name) > 32 || kind != "windows" && kind != "mac" {
		return Pair{}, ErrSettings
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.pairs) >= 8 {
		return Pair{}, errors.New("已达到 8 台接收端上限")
	}
	for _, p := range h.pairs {
		if p.Catalog && p.Name == name {
			return Pair{}, errors.New("已绑定同名电脑，请换一个名称")
		}
	}
	var data [40]byte
	if _, err := rand.Read(data[:]); err != nil {
		return Pair{}, ErrPair
	}
	p := Pair{ID: "out-pc-" + hex.EncodeToString(data[:8]), Secret: hex.EncodeToString(data[8:]), Kind: kind, Name: name, Catalog: true}
	cfg, err := credentials(p.ID, p.Secret, true)
	if err != nil {
		return Pair{}, err
	}
	pairs := append(slices.Clone(h.pairs), p)
	if h.dir != "" && store.Save(filepath.Join(h.dir, "outputs.json"), pairs) != nil {
		return Pair{}, ErrStorage
	}
	h.pairs = pairs
	h.byID[p.ID] = &device{item: registration{ID: p.ID, Kind: kind, Name: name, Root: true}, config: cfg}
	h.order = append(h.order, p.ID)
	return p, nil
}
