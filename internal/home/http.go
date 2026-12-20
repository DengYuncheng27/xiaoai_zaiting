package home

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"zaiting/internal/music"
	"zaiting/internal/output"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, msg string) { reply(w, status, object{"error": msg}) }
func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return player.ErrInvalid
	}
	return nil
}
func local(ip string) bool {
	p, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	p = p.Unmap()
	return p.IsPrivate() || p.IsLoopback() || p.IsLinkLocalUnicast()
}
func (a *App) Handler(site http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		if !local(ip) || (a.host != "" && !strings.EqualFold(r.Host, a.host)) {
			fail(w, 403, "仅允许通过设置的局域网地址访问")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: https://*.music.126.net https://y.gtimg.cn https://p.qpic.cn https://qpic.y.qq.com; base-uri 'none'; frame-ancestors 'none'; form-action 'self'; object-src 'none'")
		a.verificationPolicy(w)
		if r.URL.Path == "/amll/viewer.html" {
			// The standalone renderer only accepts local messages, never fetches
			// audio, account data, stylesheets or scripts from third parties.
			w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; base-uri 'none'; frame-ancestors 'self'; form-action 'none'")
		}
		w.Header().Set("Cache-Control", "no-store")
		if strings.HasPrefix(r.URL.Path, output.Path) && a.outputs != nil {
			a.outputs.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/stream/") && a.streams != nil {
			a.streams.ServeHTTP(w, r)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			site.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodPost {
			origin := r.Header.Get("Origin")
			if r.Header.Get("X-Zaiting") != "1" || (origin != "" && origin != a.cfg.Origin && !(a.host == "" && origin == "http://"+r.Host)) {
				fail(w, 403, "请在本机页面操作")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 8192)
		} else if r.Method != http.MethodGet && !(r.Method == http.MethodHead && strings.HasPrefix(r.URL.Path, "/api/local/")) {
			fail(w, 405, "不支持该请求")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 38*time.Second)
		defer cancel()
		v, status, err := a.api(w, r.WithContext(ctx), ip)
		if err != nil {
			if status == 0 {
				status = 400
			}
			fail(w, status, player.Message(err))
			return
		}
		if status == 0 {
			status = http.StatusOK
		}
		if v != nil {
			reply(w, status, v)
		}
	})
}
func (a *App) api(w http.ResponseWriter, r *http.Request, ip string) (any, int, error) {
	ctx := r.Context()
	route := r.Method + " " + r.URL.Path
	if route == "GET /api/health" {
		return object{"ok": true, "demo": a.cfg.Demo, "pairOnly": a.cfg.PairOnly}, 200, nil
	}
	token := ""
	if c, err := r.Cookie(cookieName); err == nil {
		token = c.Value
	}
	u := a.members.who(token)
	if a.cfg.Demo {
		u = a.members.profiles()[0]
	} else if u.ID == "" && !a.cfg.PairOnly && a.members.guestsAllowed() {
		u = profile{ID: guestID, Name: "家庭"}
	}
	if !a.cfg.Demo && !a.cfg.PairOnly && u.ID != "" {
		id := r.Header.Get(identityHeader)
		if id != "" && a.identities.library(id).cloud == nil {
			if route != "GET /api/state" {
				return nil, 404, errors.New("音乐身份不存在，请重新选择")
			}
			id = homeID
		}
		u.listenerID = id
	}
	if route == "GET /api/state" {
		return a.state(u), 200, nil
	}
	cookie := &http.Cookie{Name: cookieName, Path: "/api/", HttpOnly: true, Secure: strings.HasPrefix(a.cfg.Origin, "https:"), SameSite: http.SameSiteStrictMode, MaxAge: 30 * 86400}
	if route == "POST /api/session" && !a.cfg.Demo {
		var k keys
		if err := decode(r, &k); err != nil {
			return nil, 400, err
		}
		t, err := a.members.signin(k, ip)
		if err != nil {
			return nil, 400, err
		}
		cookie.Value = t
		// Expire a pre-upgrade cookie at the wider path, if present.
		http.SetCookie(w, cookie)
		if token != "" {
			clearLegacySession(w, cookie)
		}
		return a.state(a.members.who(t)), 200, nil
	}
	if u.ID == "" {
		return nil, 401, errors.New("请先登录家庭账号")
	}
	if r.URL.Path == "/api/outputs" || r.URL.Path == "/api/outputs/pair" || r.URL.Path == "/api/calibration" {
		return a.outputAPI(w, r, u)
	}
	if strings.HasPrefix(r.URL.Path, "/api/local/") {
		if u.ID == guestID {
			token = guestBrowser(w, r, cookie.Secure)
		}
		return a.localAPI(w, r, u, digest(token))
	}
	ok := object{"ok": true}
	params := r.URL.Query()
	switch route {
	case "POST /api/devices":
		return a.deviceAPI(r, u)
	case "POST /api/profiles", "POST /api/profile", "POST /api/voice-profile":
		return a.editProfile(r, u)
	case "GET /api/group":
		ids, err := a.available(ctx)
		if err != nil {
			return nil, 503, err
		}
		return object{"devices": ids}, 200, nil
	case "POST /api/group":
		var edit groupEdit
		if a.cfg.PairOnly {
			return nil, 403, errors.New("正在连接账号，尚未开放播放")
		}
		if err := decode(r, &edit); err != nil {
			return nil, 400, err
		}
		if err := a.changeGroup(ctx, u.actor(), edit); err != nil {
			return nil, 409, err
		}
		return a.state(u), 200, nil
	case "GET /api/lyrics", "GET /api/lyrics/words", "GET /api/comments":
		return a.readingAPI(r)
	case "GET /api/library":
		source, q := params.Get("source"), strings.TrimSpace(params.Get("query"))
		if utf8.RuneCountInString(q) > 160 {
			return nil, 400, player.ErrInvalid
		}
		if source == "recent" {
			p := a.room(params.Get("room"))
			if p == nil {
				return nil, 400, player.ErrInvalid
			}
			return music.Collection{Name: "最近播放", Songs: p.Recent(u.actor())}, 200, nil
		}
		provider := params.Get("provider")
		if raw := params.Get("linked_ms"); raw != "" && !a.cfg.Demo {
			stamp, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || music.CheckBinding(a.lib, u.actor(), provider, stamp) != nil {
				return nil, 409, errNewAccount
			}
		}
		c, err := music.Select(a.lib, provider).Browse(ctx, u.actor(), source, q)
		if err != nil {
			return nil, 400, err
		}
		if !u.Admin {
			for i, list := range c.Lists {
				if list.Mine || list.Liked {
					c.Lists[i].Owner = ""
				}
			}
		}
		return c, 200, nil
	case "GET /api/song-save", "POST /api/song-save":
		return a.songSave(r, u)
	case "GET /api/diagnostics":
		p := a.room(params.Get("room"))
		if p == nil {
			return nil, 404, player.ErrInvalid
		}
		return object{"runs": p.Diagnostics(u.actor(), u.Admin)}, 200, nil
	case "GET /api/queue":
		p := a.room(params.Get("room"))
		if p == nil {
			return nil, 400, player.ErrInvalid
		}
		s := p.Snapshot()
		s.Queue.Base = nil // Rotation data is needed only by the room.
		s.Queue.Promoted = nil
		s.Queue.DailyLinkedMS = 0
		if u.ID == guestID {
			s.Queue.History = nil
		}
		s.Queue.Current.Owner = u.displayOwner(s.Queue.Current.Owner)
		for i := range s.Queue.Next {
			s.Queue.Next[i].Owner = u.displayOwner(s.Queue.Next[i].Owner)
		}
		for i := range s.Queue.History {
			s.Queue.History[i].Owner = u.displayOwner(s.Queue.History[i].Owner)
		}
		if s.Queue.DailyFor != "" {
			s.Queue.DailyFor = u.displayOwner(s.Queue.DailyFor)
			if s.Queue.DailyFor == "" {
				s.Queue.DailyFor = guestID
			}
		}
		return s, 200, nil
	case "POST /api/action":
		if a.cfg.PairOnly {
			return nil, 403, errors.New("正在连接账号，尚未开放播放")
		}
		var cmd struct {
			Room string `json:"room"`
			player.Action
		}
		if err := decode(r, &cmd); err != nil || utf8.RuneCountInString(cmd.Query) > 180 {
			return nil, 400, player.ErrInvalid
		}
		p := a.room(cmd.Room)
		if p == nil {
			return nil, 404, errors.New("请选择音箱")
		}
		if err := a.action(ctx, cmd.Room, u.actor(), cmd.Action); err != nil {
			return nil, 409, err
		}
		return a.state(u), 200, nil
	}
	if a.cfg.Demo {
		return nil, 403, errors.New("演示模式不会连接真实账号")
	}
	if route == "POST /api/logout" && u.ID != guestID {
		if err := a.members.out(token); err != nil {
			return nil, 500, err
		}
		a.browsers.Revoke(u.ID, digest(token))
		cookie.MaxAge = -1
		http.SetCookie(w, cookie)
		clearLegacySession(w, cookie)
		return ok, 200, nil
	}
	if strings.HasPrefix(r.URL.Path, "/api/music/") {
		return a.musicSettings(w, r, u)
	}
	if !u.Admin {
		return nil, 403, errors.New("仅家庭管理员可操作")
	}
	switch route {
	case "POST /api/guest-access":
		if a.cfg.PairOnly {
			return nil, 403, errors.New("连接模式下无法开启免登录")
		}
		var v struct {
			Enabled *bool `json:"enabled"`
		}
		if decode(r, &v) != nil || v.Enabled == nil {
			return nil, 400, player.ErrInvalid
		}
		a.linkMu.Lock()
		defer a.linkMu.Unlock()
		if err := a.members.setGuestAccess(*v.Enabled); err != nil {
			return nil, 500, err
		}
		if !*v.Enabled {
			a.browsers.Revoke(guestID, "")
		}
		return ok, 200, nil
	case "POST /api/members":
		var k keys
		if err := decode(r, &k); err != nil {
			return nil, 400, err
		}
		p, err := a.members.alter(k, false)
		return p, 0, err
	case "POST /api/mi/start":
		st, err := a.mi.StartQR(ctx)
		if err != nil {
			return nil, 502, errors.New("暂时无法从小米获取二维码，请重试")
		}
		return object{"id": st.ID}, 200, nil
	case "GET /api/mi/image":
		img, ct, err := a.mi.QRImage(ctx, params.Get("id"), false)
		if err != nil {
			return nil, 502, errors.New("二维码已失效，请重试")
		}
		w.Header().Set("Content-Type", ct)
		_, _ = w.Write(img)
		return nil, 0, nil
	case "GET /api/mi/check":
		st, found := a.mi.QR()
		if !found || st.ID != params.Get("id") {
			return object{"state": "expired"}, 200, nil
		}
		return object{"state": st.State}, 200, nil
	case "POST /api/mi/cancel":
		a.mi.CancelQR()
		return ok, 200, nil
	case "POST /api/mi/sync":
		info := a.mi.Sync(ctx)
		if info.Outcome != xiaomi.SyncOK && info.Outcome != xiaomi.SyncEmpty {
			return nil, 502, errors.New("同步失败，请检查小米账号状态或重新扫码")
		}
		return object{"ok": true, "count": info.Count}, 200, nil
	case "POST /api/mi/unlink":
		if err := a.mi.Unlink(); err != nil {
			return nil, 500, errors.New("未能移除小米登录信息")
		}
		a.endGroup(nil)
		a.mu.Lock()
		defer a.mu.Unlock()
		return ok, 0, a.writeSpeakers(nil)
	case "POST /api/speaker":
		var v struct {
			ID    string `json:"id"`
			Voice *bool  `json:"voice"`
		}
		if err := decode(r, &v); err != nil || v.Voice == nil || a.cfg.PairOnly {
			return nil, 400, player.ErrInvalid
		}
		if *v.Voice && a.services.For(a.identities.voice()).Default() == "" {
			return nil, 400, errors.New("请先在家庭设置里连接一个音乐平台")
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		ds := append([]speaker(nil), a.speakers...)
		for i, d := range ds {
			if v.ID == d.ID && !a.removed(d.ID) {
				ds[i].Voice = *v.Voice
				return ok, 0, a.writeSpeakers(ds)
			}
		}
	}
	return nil, 404, errors.New("没有此功能")
}

func clearLegacySession(w http.ResponseWriter, c *http.Cookie) {
	old := *c
	old.Path = "/"
	old.MaxAge = -1
	old.Value = ""
	http.SetCookie(w, &old)
}
