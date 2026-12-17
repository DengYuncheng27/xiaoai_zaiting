package home

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/player"
	"zaiting/internal/qq"
	"zaiting/internal/store"
)

type preference struct {
	Provider string `json:"provider"`
}

func (a *App) musicPreference() string {
	return filepath.Join(a.cfg.Dir, "music-preference.json")
}

// This is the only place that installs platform clients. No network calls at
// startup. One unconfigured service must not break another connected one.
func (a *App) openMusic() error {
	var prefs preference
	if err := store.Load(a.musicPreference(), &prefs); err != nil {
		return errors.New("无法读取家庭音乐平台的设置")
	}
	client, err := qq.Open(a.cfg.Dir, os.Getenv("ZAITING_QQ_API"))
	if err != nil {
		return err
	}
	a.services = music.NewServices(prefs.Provider, music.Household{Cloud: a.members.music}, client)
	a.lib = a.services
	a.readings.services = a.services
	return a.openIdentities()
}

type link interface {
	Start(context.Context) ([]byte, error)
	QR(context.Context) (string, error)
	Cancel(context.Context)
	Logout(context.Context) error
}

// Only the default identity may change the household platform preference.
func (a *App) musicSettings(w http.ResponseWriter, r *http.Request, u profile) (any, int, error) {
	id := musicIdentity(u.actor())
	if id == homeID && !u.Admin {
		return nil, 403, errors.New("只有管理员能管理家庭音乐账号")
	}
	if r.Method != "POST" {
		return nil, 404, player.ErrInvalid
	}
	ctx := r.Context()
	action := strings.TrimPrefix(r.URL.Path, "/api/music/")
	ok := object{"ok": true}
	if action == "preferred" {
		if id != homeID {
			return nil, 403, errors.New("请在家庭身份下设置默认平台")
		}
		var prefs preference
		if decode(r, &prefs) != nil {
			return nil, 400, player.ErrInvalid
		}
		a.linkMu.Lock()
		defer a.linkMu.Unlock()
		p := a.services.Provider(prefs.Provider)
		if p == nil {
			return nil, 400, music.ErrProvider
		}
		if state := p.Account(); !state.Linked || state.Expired {
			return nil, 400, errors.New("请先连接" + p.Label())
		}
		if err := store.Save(a.musicPreference(), prefs); err != nil {
			return nil, 500, errors.New("音乐平台设置未保存，请检查数据目录权限")
		}
		a.services.Prefer(p.Name())
		return ok, 200, nil
	}
	name := r.URL.Query().Get("provider")
	if name == "" {
		name = music.NetEase
	}
	lib := a.identities.library(id)
	n := lib.cloud
	service, found := a.services.For(u.actor()).Provider(name).(link)
	if name != music.NetEase && !found {
		return nil, 400, music.ErrProvider
	}
	switch action {
	case "start":
		if name == music.NetEase {
			return a.startNetease(w, r, n)
		}
		image, err := service.Start(ctx)
		if err != nil {
			return nil, 502, err
		}
		w.Header().Set("Content-Type", http.DetectContentType(image))
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(image)
		return nil, 0, nil
	case "check":
		lib.edits.write.Lock()
		defer lib.edits.write.Unlock()
		lib.edits.link.Lock()
		defer lib.edits.link.Unlock()
		var state string
		var err error
		if name == music.NetEase {
			state, err = a.checkNetease(r, n)
		} else {
			state, err = service.QR(ctx)
		}
		if err != nil {
			return nil, 502, err
		}
		if state == online.QRDone {
			a.browsers.RevokeProvider(streamProvider(id, name))
			a.revokeGroupProvider(id, name)
		}
		return a.musicLoginStatus(state), 200, nil
	case "cancel":
		if name == music.NetEase {
			return a.cancelNetease(r, n)
		}
		service.Cancel(ctx)
		return ok, 200, nil
	case "unlink":
		lib.edits.write.Lock()
		defer lib.edits.write.Unlock()
		lib.edits.link.Lock()
		defer lib.edits.link.Unlock()
		var err error
		if name == music.NetEase {
			err = n.Logout(ctx)
		} else {
			err = service.Logout(ctx)
		}
		if err != nil {
			return nil, 500, err
		}
		a.browsers.RevokeProvider(streamProvider(id, name))
		a.revokeGroupProvider(id, name)
		return ok, 200, nil
	}
	return nil, 404, player.ErrInvalid
}
