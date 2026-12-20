package home

import (
	"errors"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"zaiting/internal/player"
	"zaiting/internal/store"
)

// Keep removals separate from discovery so that reconnects and partial
// Xiaomi syncs never undo them. Pairing, calibration and queues survive.
type deviceSettings struct {
	Choices map[string]deviceChoice `json:"choices"`
	Removed map[string]string       `json:"removed"`
	Names   map[string]string       `json:"names"`
}
type deviceChoice struct {
	Default string   `json:"default,omitempty"`
	Hidden  []string `json:"hidden,omitempty"`
}
type deviceEdit struct {
	Action string   `json:"action"`
	IDs    []string `json:"ids"`
	Name   string   `json:"name"`
}

func (u profile) deviceKey() string { return u.ID + "/" + musicIdentity(u.actor()) }
func (a *App) deviceFile() string   { return filepath.Join(a.cfg.Dir, "device-settings.json") }
func (a *App) loadDevices() error {
	a.devices = deviceSettings{Choices: map[string]deviceChoice{}, Removed: map[string]string{}, Names: map[string]string{}}
	if a.cfg.Demo {
		return nil
	}
	if err := store.Load(a.deviceFile(), &a.devices); err != nil {
		return err
	}
	if a.devices.Choices == nil || a.devices.Removed == nil || a.devices.Names == nil {
		return errors.New("设备设置损坏，请检查私有数据目录")
	}
	return nil
}

// Caller holds mu. Never include raw hardware IDs in a response.
func (a *App) removed(id string) bool { _, ok := a.devices.Removed[id]; return ok }
func (a *App) speakerName(d speaker) string {
	if name := a.devices.Names[d.ID]; name != "" {
		return name
	}
	return d.Name
}

func (a *App) deviceAPI(r *http.Request, u profile) (any, int, error) {
	var e deviceEdit
	if a.cfg.PairOnly || decode(r, &e) != nil || len(e.IDs) == 0 || len(e.IDs) > 256 || len(e.IDs) > 1 && e.Action != "remove" {
		return nil, 400, player.ErrInvalid
	}
	switch e.Action {
	case "remove", "restore", "rename":
		if !u.Admin {
			return nil, 403, errors.New("请登录家庭管理员账号管理家庭设备")
		}
	case "default", "clear", "hide", "show":
		if u.ID == guestID && musicIdentity(u.actor()) == homeID {
			return nil, 403, errors.New("免登录家庭的偏好只保存在当前浏览器")
		}
	default:
		return nil, 400, player.ErrInvalid
	}
	if err := a.editDevices(e, u); err != nil {
		return nil, 409, err
	}
	return a.state(u), 200, nil
}

func (a *App) editDevices(e deviceEdit, u profile) error {
	// No new playback, voice command, group or audition between validating
	// the whole batch and committing it. Publish only after a successful save.
	if e.Action == "remove" || e.Action == "restore" {
		a.routing.Lock()
		defer a.routing.Unlock()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	next := deviceSettings{Choices: maps.Clone(a.devices.Choices), Removed: maps.Clone(a.devices.Removed), Names: maps.Clone(a.devices.Names)}
	key := u.deviceKey()
	pref := next.Choices[key]
	names := map[string]string{}
	for _, d := range a.speakers {
		names[d.ID] = a.speakerName(d)
	}
	for _, d := range a.outputs.List() {
		names[d.ID] = d.Name
	}
	for i, id := range e.IDs {
		name, known := names[id]
		if id == "" || slices.Contains(e.IDs[:i], id) {
			return player.ErrInvalid
		}
		if e.Action == "restore" {
			if !a.removed(id) {
				return player.ErrInvalid
			}
			delete(next.Removed, id)
			continue
		}
		if e.Action == "clear" && pref.Default == id {
			pref.Default = ""
			next.Choices[key] = pref
			continue
		}
		if (!known && id != "local") || a.removed(id) {
			return errors.New("设备列表已变化，请重新选择")
		}
		switch e.Action {
		case "remove":
			if !known {
				return player.ErrInvalid
			}
			if a.testing(id) || a.group != nil && slices.Contains(a.group.members, id) {
				return errors.New("请先结束试听或将「" + name + "」移出全屋播放")
			}
			if p := a.players[id]; p != nil {
				if s := p.Status(); s.Playing || s.Busy != "" {
					return errors.New("请先暂停「" + name + "」并等待当前操作完成")
				}
			}
			next.Removed[id] = name
			for k, c := range next.Choices {
				if c.Default == id {
					c.Default = ""
					next.Choices[k] = c
				}
			}
		case "rename":
			alias := strings.TrimSpace(e.Name)
			if !slices.ContainsFunc(a.speakers, func(d speaker) bool { return d.ID == id }) || alias == "" || utf8.RuneCountInString(alias) > 40 || strings.IndexFunc(alias, unicode.IsControl) >= 0 {
				return player.ErrInvalid
			}
			next.Names[id] = alias
		case "default":
			if slices.Contains(pref.Hidden, id) {
				return player.ErrInvalid
			}
			pref.Default = id
			next.Choices[key] = pref
		case "hide", "show":
			if id == "local" {
				return player.ErrInvalid
			}
			pref.Hidden = slices.DeleteFunc(slices.Clone(pref.Hidden), func(v string) bool { return v == id })
			if e.Action == "hide" {
				pref.Hidden = append(pref.Hidden, id)
			}
			next.Choices[key] = pref
		default:
			return player.ErrInvalid
		}
	}
	if !a.cfg.Demo && store.Save(a.deviceFile(), next) != nil {
		return errors.New("无法保存设备设置，请检查存储空间")
	}
	a.devices = next
	return nil
}
