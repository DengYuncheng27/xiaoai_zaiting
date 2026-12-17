package home

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"
	"zaiting/internal/auth"
	"zaiting/internal/diagnostic"
	"zaiting/internal/media"
	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/player"
)

// This cookie only isolates temporary audio between guest browsers. It is
// never accepted for login and never creates a stored household session.
func guestBrowser(w http.ResponseWriter, r *http.Request, secure bool) string {
	const name = "zt_browser"
	if c, err := r.Cookie(name); err == nil && c.Value != "" {
		return c.Value
	}
	token := auth.NewToken()
	http.SetCookie(w, &http.Cookie{Name: name, Value: token, Path: "/api/local/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
	return token
}

// A clip stays with the same browser even if its active library changes.
func (a *App) localAPI(w http.ResponseWriter, r *http.Request, u profile, session string) (any, int, error) {
	if a.cfg.PairOnly {
		return nil, 403, errors.New("当前处于只读连接模式")
	}
	ctx := r.Context()
	path := strings.TrimPrefix(r.URL.Path, "/api/local/")
	if r.Method == http.MethodPost && path != "prepare" && !a.cfg.Demo && a.services.For(u.actor()).Default() == "" {
		return nil, 403, online.ErrNotSigned
	}
	if r.Method == "GET" || r.Method == "HEAD" {
		if a.cfg.Demo && strings.HasPrefix(path, "demo/") {
			id := strings.TrimSuffix(strings.TrimPrefix(path, "demo/"), ".wav")
			list, err := a.lib.Browse(ctx, u.ID, "song", id)
			if err != nil || len(list.Songs) != 1 {
				return nil, 404, online.ErrEmpty
			}
			media.Silence(w, r, list.Songs[0].DurationMS)
			return nil, 0, nil
		}
		a.browsers.Serve(w, r, u.ID, session)
		return nil, 0, nil
	}
	// Attach only timings and safe labels. The temporary server-side trace is
	// discarded after this response and never enters any room's history.
	var trace diagnostic.Log
	ctx = trace.Begin(ctx, u.ID, "本机", "网页请求")
	data, status, err := a.localPost(r.WithContext(ctx), u, session, path)
	diagnostic.End(ctx, player.Message(err))
	if err != nil {
		data = object{"error": player.Message(err)}
	}
	if steps := trace.List(u.ID, false)[0].Steps[1:]; len(steps) > 0 {
		data["steps"] = steps
	}
	return data, status, nil
}

func (a *App) localPost(r *http.Request, u profile, session, path string) (object, int, error) {
	ctx := r.Context()
	switch path {
	case "mix":
		var input struct {
			LinkedMS int64    `json:"linked_ms"`
			Provider string   `json:"provider"`
			Recent   []string `json:"recent"`
		}
		if decode(r, &input) != nil || len(input.Recent) > 50 {
			return nil, 400, player.ErrInvalid
		}
		for _, id := range input.Recent {
			if _, _, e := music.SplitID(id); e != nil {
				return nil, 400, player.ErrInvalid
			}
		}
		if !a.cfg.Demo && music.CheckBinding(a.lib, u.actor(), input.Provider, input.LinkedMS) != nil {
			return nil, 409, errNewAccount
		}
		list, err := music.Mix(ctx, a.lib, u.actor(), input.Provider, input.Recent)
		if err != nil {
			return nil, 400, err
		}
		return object{"list": list}, 200, nil
	case "interpret":
		var input struct {
			Phrase string `json:"phrase"`
		}
		if decode(r, &input) != nil || utf8.RuneCountInString(input.Phrase) > 180 {
			return nil, 400, player.ErrInvalid
		}
		act, err := player.Interpret(input.Phrase)
		if err != nil {
			return nil, 400, err
		}
		if act.Source == "request" {
			song, err := music.Lookup(ctx, music.Select(a.lib, act.Provider), u.actor(), act.Query, act.Artist)
			if err != nil {
				return nil, 400, err
			}
			return object{"action": object{"kind": act.Kind, "song": song}}, 200, nil
		}
		return object{"action": act}, 200, nil
	case "prepare":
		var in struct {
			LinkedMS int64  `json:"linked_ms"`
			ID       string `json:"id"`
			Tab      string `json:"tab"`
		}
		if decode(r, &in) != nil || len(in.Tab) < 10 || len(in.Tab) > 64 {
			return nil, 400, player.ErrInvalid
		}
		provider, _, err := music.SplitID(in.ID)
		if err != nil || a.cfg.Demo && provider != music.NetEase {
			return nil, 400, player.ErrInvalid
		}
		if a.cfg.Demo {
			if _, err = a.lib.Browse(ctx, u.ID, "song", in.ID); err != nil {
				return nil, 404, err
			}
			return object{"path": "/api/local/demo/" + in.ID + ".wav"}, 200, nil
		}
		if music.CheckBinding(a.lib, u.actor(), provider, in.LinkedMS) != nil {
			return nil, 422, music.ErrBinding
		}
		if a.services.For(u.actor()).Default() == "" {
			return nil, 403, online.ErrNotSigned
		}
		select {
		case a.preparing <- struct{}{}:
			defer func() { <-a.preparing }()
		case <-ctx.Done():
			return nil, 408, ctx.Err()
		}
		services := a.services.For(u.actor())
		n := services.Provider(provider)
		if n == nil {
			return nil, 400, music.ErrProvider
		}
		stamp := n.Account().LinkedMS
		diagnostic.Start(ctx, "music", "获取完整播放权限", n.Label())
		raw, err := services.ResolveBound(ctx, music.Song{ID: in.ID}, in.LinkedMS)
		if err != nil {
			if errors.Is(err, online.ErrNoAudio) || errors.Is(err, online.ErrRestricted) || errors.Is(err, online.ErrTrial) || errors.Is(err, music.ErrBinding) {
				return nil, 422, err
			}
			return nil, 502, err
		}
		diagnostic.Start(ctx, "music", "读取音频开头", "验证 MP3 格式")
		clip, err := media.Open(ctx, raw)
		if err != nil {
			if errors.Is(err, online.ErrNoAudio) {
				return nil, 422, err
			}
			return nil, 502, err
		}
		edits := a.editsFor(u.actor())
		edits.link.Lock()
		defer edits.link.Unlock()
		a.linkMu.Lock()
		defer a.linkMu.Unlock()
		if u.ID == guestID && !a.members.guestsAllowed() {
			clip.Close()
			return nil, 401, errors.New("请先登录家庭账号")
		}
		if current := n.Account(); !current.Linked || current.Expired || stamp != current.LinkedMS || ctx.Err() != nil {
			clip.Close()
			return nil, 403, online.ErrNotSigned
		}
		return object{"path": a.browsers.AddFrom(u.ID, session, in.Tab, streamProvider(musicIdentity(u.actor()), provider), clip)}, 200, nil
	}
	return nil, 404, player.ErrInvalid
}
