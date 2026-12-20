package home

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"zaiting/internal/auth"
	"zaiting/internal/media"
	"zaiting/internal/output"
	"zaiting/internal/player"
)

func desktop(d output.Info) speaker {
	hardware := map[string]string{"mac": "macOS", "windows": "Windows", "airplay": "AirPlay", "dlna": "DLNA"}[d.Kind]
	return speaker{ID: d.ID, Name: d.Name, Hardware: hardware}
}
func (a *App) openOutput(id string) (*player.Room, error) {
	device := a.cfg.MiPlay.Group([]string{id}, a.Resolve)
	return player.OpenOutput(a.lib, device, filepath.Join(a.cfg.Dir, "room-"+id+".json"))
}

func (a *App) outputAPI(w http.ResponseWriter, r *http.Request, u profile) (any, int, error) {
	if a.outputs == nil || a.cfg.PairOnly || a.cfg.Demo {
		return nil, 403, errors.New("当前服务未启用播放接收端")
	}
	ctx := r.Context()
	switch r.Method + " " + r.URL.Path {
	case "GET /api/outputs":
		a.mu.RLock()
		devices := slices.DeleteFunc(a.outputs.Inventory(), func(d output.Info) bool { return a.removed(d.ID) || d.Hidden && !u.Admin })
		a.mu.RUnlock()
		res := object{"devices": devices}
		if u.Admin {
			res["packages"] = a.receiverPackages()
		}
		return res, 200, nil
	case "POST /api/outputs":
		var edit output.Edit
		if decode(r, &edit) != nil || edit.ID == "" || (!edit.Add && edit.Alias == nil && edit.Hidden == nil && edit.Offset == nil) {
			return nil, 400, player.ErrInvalid
		}
		if !u.Admin && edit.Hidden != nil {
			return nil, 403, errors.New("请登录家庭管理员账号移除设备")
		}
		if err := a.changeOutput(ctx, edit, u.Admin); err != nil {
			return nil, 409, err
		}
		return a.state(u), 200, nil
	case "POST /api/outputs/pair":
		if !u.Admin {
			return nil, 403, errors.New("请登录家庭管理员账号添加电脑")
		}
		var q struct {
			Name, Kind string
			Bundle     bool
		}
		if decode(r, &q) != nil {
			return nil, 400, player.ErrInvalid
		}
		var kit []binaryFile
		if q.Bundle {
			kit = a.receiverKit(q.Kind)
			if len(kit) == 0 {
				return nil, 409, errors.New("接收程序暂不可用，请选择只下载配置")
			}
		}
		p, err := a.outputs.PairComputer(q.Name, q.Kind)
		if err != nil {
			return nil, 409, err
		}
		config := object{"id": p.ID, "secret": p.Secret, "host": a.host, "device": "auto", "discover": true}
		if q.Bundle {
			downloadKit(w, q.Kind, kit, config)
			return nil, 200, nil
		}
		return config, 200, nil
	case "POST /api/calibration":
		var q beatRequest
		if decode(r, &q) != nil {
			return nil, 400, player.ErrInvalid
		}
		result, err := a.testOutput(ctx, q)
		if err != nil {
			return nil, 409, err
		}
		return result, 200, nil
	}
	return nil, 404, player.ErrInvalid
}

func (a *App) changeOutput(ctx context.Context, e output.Edit, admin bool) error {
	a.routing.Lock()
	defer a.routing.Unlock()
	if !a.outputs.Has(e.ID) {
		return output.ErrNotFound
	}
	a.mu.RLock()
	if a.removed(e.ID) || !admin && slices.ContainsFunc(a.outputs.Inventory(), func(d output.Info) bool { return d.ID == e.ID && d.Hidden }) {
		a.mu.RUnlock()
		return output.ErrNotFound
	}
	p, g := a.players[e.ID], a.group
	a.mu.RUnlock()
	if e.Hidden != nil && *e.Hidden && (g != nil && slices.Contains(g.members, e.ID) || p != nil && p.Status().Playing || a.testing(e.ID)) {
		return errors.New("请先暂停播放、结束试听或移出全屋组合，再隐藏设备")
	}
	if p == nil && e.Add {
		for _, d := range a.outputs.Inventory() {
			if d.ID == e.ID && !d.Added && d.Mirror != "" && !d.FixedVolume {
				if twin := a.room(d.Mirror); twin != nil {
					if level := twin.Status().Volume; level >= 0 && level < d.Level {
						if err := a.outputs.Volume(ctx, d.ID, "", level); err != nil {
							return err
						}
					}
				}
			}
		}
		var err error
		p, err = a.openOutput(e.ID)
		if err != nil {
			return output.ErrStorage
		}
	}
	if err := a.outputs.Change(ctx, e); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if p != nil {
		a.players[e.ID] = p
	}
	a.desktops = nil
	for _, d := range a.outputs.List() {
		a.desktops = append(a.desktops, desktop(d))
	}
	return nil
}

var errMirror = errors.New("这是同一台音箱，请先暂停另一种连接的播放或将它移出全屋组合")
var errTesting = errors.New("音箱正在试听，请先停止试听")

// Called under the routing lock. AirPlay and Xiaoai may address the same
// physical speaker. Reserve both paths for an active group or test tone.
func (a *App) conflict(id string, g *playGroup) error {
	if a.testing(id) {
		return errTesting
	}
	for _, d := range a.outputs.List() {
		if d.Mirror == "" {
			continue
		}
		var other string
		switch id {
		case d.ID:
			other = d.Mirror
		case d.Mirror:
			other = d.ID
		default:
			continue
		}
		if a.testing(other) || g != nil && slices.Contains(g.members, other) {
			return errMirror
		}
		if p := a.room(other); p != nil {
			s := p.Status()
			if s.Playing || s.Busy != "" {
				return errMirror
			}
		}
	}
	return nil
}

type beatRequest struct {
	Output    string `json:"output"`
	Reference string `json:"reference"`
	Stop      string `json:"stop"`
}
type calibration struct {
	id      string
	members []string
	sender  *media.Group
	timer   *time.Timer
}

func (a *App) testing(id string) bool {
	return a.calibration != nil && slices.Contains(a.calibration.members, id)
}
func (a *App) stopTest(id string) {
	c := a.calibration
	if c == nil || id != "" && id != c.id {
		return
	}
	a.calibration = nil
	c.timer.Stop()
	c.sender.Release()
}
func (a *App) testOutput(ctx context.Context, q beatRequest) (object, error) {
	a.routing.Lock()
	defer a.routing.Unlock()
	if q.Stop != "" {
		a.stopTest(q.Stop)
		return object{"ok": true}, nil
	}
	if q.Output == "" || q.Output == q.Reference {
		return nil, player.ErrInvalid
	}
	if a.calibration != nil {
		return nil, errTesting
	}
	ids := []string{q.Output}
	if q.Reference != "" {
		ids = append(ids, q.Reference)
	}
	ds := a.outputs.List()
	if !slices.ContainsFunc(ds, func(d output.Info) bool { return d.ID == q.Output && (len(ids) == 1 || !d.Standalone()) }) {
		return nil, output.ErrNotFound
	}
	a.mu.RLock()
	g := a.group
	a.mu.RUnlock()
	if g != nil && g.room.Status().Playing {
		return nil, errors.New("全屋播放中，可直接听着音乐调节，或暂停后再试拍")
	}
	for _, id := range ids {
		if err := a.conflict(id, g); err != nil {
			return nil, err
		}
		p := a.room(id)
		if p == nil || g != nil && id == g.id {
			return nil, output.ErrNotFound
		}
		if p.Status().Playing {
			return nil, errors.New("音箱正在播放，请暂停后再试听")
		}
		if a.outputs.Has(id) {
			if !slices.ContainsFunc(ds, func(d output.Info) bool { return d.ID == id && d.Online && (len(ids) == 1 || !d.Standalone()) }) {
				return nil, output.ErrOffline
			}
		} else if !a.cfg.MiPlay.HasSender() {
			return nil, media.ErrBridge
		}
	}
	c := &calibration{id: auth.NewToken()[:16], members: ids, sender: a.cfg.MiPlay.Group(ids, nil)}
	length, err := c.sender.TestBeat(ctx)
	if err != nil {
		c.sender.Release()
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		c.sender.Release()
		return nil, err
	}
	a.calibration = c
	// Includes the scheduled start and downstream buffering. A delayed Stop
	// cannot silence the next test, even from a different browser.
	duration := length + 1400*time.Millisecond
	c.timer = time.AfterFunc(duration, func() {
		a.routing.Lock()
		defer a.routing.Unlock()
		a.stopTest(c.id)
	})
	return object{"id": c.id, "duration": duration.Milliseconds()}, nil
}
