package home

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/skip2/go-qrcode"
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
	return nil
}

type link interface {
	Start(context.Context) ([]byte, error)
	QR(context.Context) (string, error)
	Cancel(context.Context)
	Logout(context.Context) error
}
type neteaseLink struct{ *online.Netease }

func (l neteaseLink) Start(ctx context.Context) ([]byte, error) {
	v, err := l.StartQR(ctx)
	if err != nil {
		return nil, err
	}
	return qrcode.Encode(v, qrcode.Medium, 320)
}
func (l neteaseLink) Cancel(context.Context) { l.CancelQR() }

// The administrator check is in api, before every login route including
// QR status and cancellation. An unknown name never acts on another account.
func (a *App) musicSettings(w http.ResponseWriter, r *http.Request) (any, int, error) {
	if r.Method != "POST" {
		return nil, 404, player.ErrInvalid
	}
	ctx := r.Context()
	action := strings.TrimPrefix(r.URL.Path, "/api/music/")
	ok := object{"ok": true}
	if action == "preferred" {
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
	p := a.services.Provider(name)
	service, found := p.(link)
	if name == music.NetEase {
		service, found = neteaseLink{a.members.music}, true
	}
	if !found {
		return nil, 400, music.ErrProvider
	}
	switch action {
	case "start":
		image, err := service.Start(ctx)
		if err != nil {
			return nil, 502, err
		}
		w.Header().Set("Content-Type", http.DetectContentType(image))
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(image)
		return nil, 0, nil
	case "check":
		a.saves.write.Lock()
		defer a.saves.write.Unlock()
		a.linkMu.Lock()
		defer a.linkMu.Unlock()
		state, err := service.QR(ctx)
		if err != nil {
			return nil, 502, err
		}
		if state == online.QRDone {
			a.browsers.RevokeProvider(name)
			a.revokeGroupProvider(name)
		}
		return object{"state": state}, 200, nil
	case "cancel":
		service.Cancel(ctx)
		return ok, 200, nil
	case "unlink":
		a.saves.write.Lock()
		defer a.saves.write.Unlock()
		a.linkMu.Lock()
		defer a.linkMu.Unlock()
		if err := service.Logout(ctx); err != nil {
			return nil, 500, err
		}
		a.browsers.RevokeProvider(name)
		a.revokeGroupProvider(name)
		return ok, 200, nil
	}
	return nil, 404, player.ErrInvalid
}
