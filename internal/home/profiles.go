package home

import (
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
	"zaiting/internal/auth"
	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/store"
)

// Music identities are shared choices on a trusted network. An ID selects a
// library and a requester. It can never stand in for a household login.
const homeID = "home"
const identityHeader = "X-Zaiting-Profile"

var personalID = regexp.MustCompile("^p-[a-z2-7]{16}$")

type listener struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Avatar int    `json:"avatar"`
}
type listenerView struct {
	listener
	Linked  bool `json:"linked"`
	VIP     bool `json:"vip"`
	Expired bool `json:"expired"`
}
type profileSettings struct {
	List  []listener `json:"list"`
	Voice string     `json:"voice"`
}
type profileLibrary struct {
	cloud    *online.Netease
	services *music.Services
	edits    *songSaves
}
type identityStore struct {
	mu        sync.RWMutex
	settings  profileSettings
	libraries map[string]profileLibrary
	dir       string
}

func (d *identityStore) path() string { return filepath.Join(d.dir, "music-profiles.json") }
func (d *identityStore) library(id string) profileLibrary {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.libraries[id]
}
func (d *identityStore) newLibrary(id string) profileLibrary {
	n := &online.Netease{Client: &http.Client{Timeout: 10 * time.Second}, File: filepath.Join(d.dir, "cloud-"+id+".json")}
	return profileLibrary{n, music.NewServices(music.NetEase, music.Household{Cloud: n}), new(songSaves)}
}
func (a *App) openIdentities() error {
	d := &a.identities
	d.dir = a.cfg.Dir
	d.libraries = map[string]profileLibrary{homeID: {a.members.music, a.services, &a.saves}}
	d.settings = profileSettings{List: []listener{{ID: homeID, Name: "家庭"}}, Voice: homeID}
	if err := store.Load(d.path(), &d.settings); err != nil {
		return err
	}
	invalid := errors.New("音乐身份设置损坏，请检查私有数据目录")
	if len(d.settings.List) == 0 || d.settings.List[0].ID != homeID {
		return invalid
	}
	for i, p := range d.settings.List {
		if !validListener(p) {
			return invalid
		}
		if i == 0 {
			continue
		}
		if !personalID.MatchString(p.ID) || d.libraries[p.ID].cloud != nil {
			return invalid
		}
		entry := d.newLibrary(p.ID)
		if err := entry.cloud.Load(); err != nil {
			return err
		}
		d.libraries[p.ID] = entry
	}
	if d.libraries[d.settings.Voice].cloud == nil {
		return invalid
	}
	a.services.SetMemberResolver(func(id string) *music.Services {
		// Includes pre-upgrade queue owners.
		if !strings.HasPrefix(id, "p-") {
			return a.services
		}
		return d.library(id).services
	})
	return nil
}
func validListener(p listener) bool {
	return strings.TrimSpace(p.Name) != "" && utf8.RuneCountInString(p.Name) <= 24 && strings.IndexFunc(p.Name, unicode.IsControl) < 0 && p.Avatar >= 0 && p.Avatar < 16
}

func (u profile) actor() string {
	if u.listenerID != "" {
		return u.listenerID
	}
	return u.ID // compatibility with pre-profile clients
}
func musicIdentity(owner string) string {
	if strings.HasPrefix(owner, "p-") {
		return owner
	}
	return homeID
}
func (d *identityStore) voice() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.settings.Voice
}
func (d *identityStore) describe(p listener) listenerView {
	ac := d.libraries[p.ID].cloud.Account()
	return listenerView{p, ac.Linked, ac.VIP, ac.Expired}
}
func (d *identityStore) populate(res object, u profile) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	all := make([]listenerView, 0, len(d.settings.List))
	for _, p := range d.settings.List {
		view := d.describe(p)
		all = append(all, view)
		if p.ID == musicIdentity(u.actor()) {
			res["profile"] = view
		}
	}
	res["profiles"] = all
	if u.Admin {
		res["voiceProfile"] = d.settings.Voice
	}
}

func (a *App) editProfile(r *http.Request, u profile) (any, int, error) {
	if a.cfg.Demo || a.cfg.PairOnly {
		return nil, 403, errors.New("请在家庭播放器里管理音乐身份")
	}
	d := &a.identities
	if r.URL.Path == "/api/voice-profile" {
		if !u.Admin {
			return nil, 403, errors.New("只有管理员能设置小爱点歌身份")
		}
		var q struct {
			ID string `json:"id"`
		}
		if decode(r, &q) != nil {
			return nil, 400, errors.New("请选择已有的音乐身份")
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		next := d.settings
		if d.libraries[q.ID].cloud == nil {
			return nil, 400, errors.New("请选择已有的音乐身份")
		}
		if d.libraries[q.ID].services.Default() == "" {
			return nil, 400, errors.New("请先为这个身份连接音乐账号")
		}
		next.Voice = q.ID
		if err := d.save(next); err != nil {
			return nil, 500, err
		}
		return object{"ok": true}, 200, nil
	}
	var q struct {
		Name   string `json:"name"`
		Avatar int    `json:"avatar"`
	}
	if err := decode(r, &q); err != nil {
		return nil, 400, err
	}
	p := listener{Name: strings.TrimSpace(q.Name), Avatar: q.Avatar}
	if !validListener(p) {
		return nil, 400, errors.New("请选择头像，名字限 1 至 24 个字")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	next := d.settings
	creating := r.URL.Path == "/api/profiles"
	if creating {
		if len(next.List) >= 64 {
			return nil, 400, errors.New("音乐身份数量已达上限")
		}
		p.ID = "p-" + auth.NewToken()[:16]
	} else {
		p.ID = musicIdentity(u.actor())
		if p.ID == homeID && !u.Admin {
			return nil, 403, errors.New("只有管理员能修改家庭默认身份")
		}
	}
	next.List = slices.Clone(next.List)
	for i, other := range next.List {
		if other.ID == p.ID {
			next.List[i] = p
			continue
		}
		if strings.EqualFold(p.Name, other.Name) {
			return nil, 409, errors.New("已有同名身份，换个名字试试")
		}
	}
	if creating {
		next.List = append(next.List, p)
	}
	if err := d.save(next); err != nil {
		return nil, 500, err
	}
	if creating {
		d.libraries[p.ID] = d.newLibrary(p.ID)
	}
	return d.describe(p), 200, nil
}
func (d *identityStore) save(next profileSettings) error {
	if err := store.Save(d.path(), next); err != nil {
		return errors.New("无法保存音乐身份，请检查数据目录权限")
	}
	d.settings = next
	return nil
}

// Never send a household account identifier to the identity picker.
func (u profile) displayOwner(owner string) string {
	if owner == "" {
		return ""
	}
	if u.listenerID != "" {
		return musicIdentity(owner)
	}
	if u.ID == guestID {
		return ""
	}
	return owner
}

func (a *App) editsFor(actor string) *songSaves {
	if musicIdentity(actor) == homeID {
		return &a.saves
	}
	return a.identities.library(actor).edits
}

// Namespace ephemeral clips by both identity and service.
func streamProvider(identity, provider string) string {
	if identity == homeID {
		return provider
	}
	return identity + ":" + provider
}
