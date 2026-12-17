package home

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"zaiting/internal/music"
	"zaiting/internal/player"
)

// Only the membership previews reuse the picker snapshot. A write always
// checks current ownership again, under the same lock as account switches.
// Playback and local stream preparation never wait for a library edit.
type songSaves struct {
	write   sync.Mutex
	link    sync.Mutex // publish audio only if this identity still has the same account
	mu      sync.Mutex
	choices map[string]listChoices
	reading int
}
type listChoices struct {
	linked int64
	until  time.Time
	ids    map[string]bool
}

func (a *App) saveLists(ctx context.Context, member, platform string, linked int64) ([]music.List, listChoices, error) {
	c, err := music.Select(a.lib, platform).Browse(ctx, member, "lists", "")
	if err != nil {
		return nil, listChoices{}, err
	}
	lists := []music.List{}
	ids := map[string]bool{}
	for _, l := range c.Lists {
		p, _, err := music.SplitID(l.ID)
		if err != nil || p != platform || !l.Editable || !l.Mine || l.Liked || ids[l.ID] {
			continue
		}
		ids[l.ID] = true
		l.Owner = ""
		lists = append(lists, l)
	}
	s := a.editsFor(member)
	s.mu.Lock()
	if s.choices == nil {
		s.choices = make(map[string]listChoices)
	}
	choices := listChoices{linked, time.Now().Add(3 * time.Minute), ids}
	s.choices[platform] = choices
	s.mu.Unlock()
	return lists, choices, nil
}

type songSaveRequest struct {
	Song                 string `json:"song"`
	Linked               *int64 `json:"linked_ms"`
	Liked                *bool  `json:"liked"`
	List                 string `json:"list"`
	picker, writing      bool
	platform, song, list string
}

var errNewAccount = errors.New("音乐账号已更换或已过期，请刷新后重试")

func (a *App) songSave(r *http.Request, u profile) (any, int, error) {
	writing := r.Method == http.MethodPost
	if a.cfg.PairOnly || (writing && u.ID == guestID && musicIdentity(u.actor()) == homeID) {
		return nil, 403, errors.New("请登录家庭账号后再收藏歌曲")
	}
	var req songSaveRequest
	s := a.editsFor(u.actor())
	if writing {
		if decode(r, &req) != nil || req.Linked == nil || (req.Liked == nil) == (req.List == "") {
			return nil, 400, player.ErrInvalid
		}
		if !s.write.TryLock() {
			return nil, 409, errors.New("正在更新音乐账号或歌单，请稍后再试")
		}
		defer s.write.Unlock()
	} else {
		q := r.URL.Query()
		stamp, err := strconv.ParseInt(q.Get("linked_ms"), 10, 64)
		req.picker = q.Get("lists") == "1"
		if err != nil || req.picker && q.Get("list") != "" {
			return nil, 400, player.ErrInvalid
		}
		req.Song, req.List, req.Linked = q.Get("song"), q.Get("list"), &stamp
		s.mu.Lock()
		if s.reading >= 8 {
			s.mu.Unlock()
			return nil, 429, errors.New("正在读取歌单，请稍后重试")
		}
		s.reading++
		s.mu.Unlock()
		defer func() { s.mu.Lock(); s.reading--; s.mu.Unlock() }()
	}
	platform, song, err := music.SplitID(req.Song)
	if err != nil {
		return nil, 400, music.ErrID
	}
	req.platform, req.song, req.writing = platform, song, writing
	if req.List != "" {
		p, id, e := music.SplitID(req.List)
		if e != nil || p != platform {
			return nil, 400, music.ErrID
		}
		req.list = id
	}
	linked := *req.Linked
	var editor music.Editor
	var valid func() bool
	if a.cfg.Demo {
		if platform != music.NetEase || linked != 0 {
			return nil, 400, music.ErrID
		}
		editor, _ = a.lib.(music.Editor)
	} else {
		p := a.services.For(u.actor()).Provider(platform)
		if p == nil {
			return nil, 400, music.ErrProvider
		}
		valid = func() bool {
			acc := p.Account()
			return acc.Linked && !acc.Expired && acc.LinkedMS == linked
		}
		if !valid() {
			return nil, 409, errNewAccount
		}
		editor, _ = p.(music.Editor)
	}
	result, code, e := a.saveOperation(r.Context(), u.actor(), req, editor)
	// Do not show the last account's response after a switch.
	if !writing && valid != nil && !valid() {
		return nil, 409, errNewAccount
	}
	return result, code, e
}

func (a *App) saveOperation(ctx context.Context, member string, req songSaveRequest, editor music.Editor) (any, int, error) {
	platform, song, list := req.platform, req.song, req.list
	if editor == nil {
		return nil, 400, music.ErrProvider
	}
	if req.picker {
		lists, _, err := a.saveLists(ctx, member, platform, *req.Linked)
		if err != nil {
			return nil, 502, err
		}
		return object{"lists": lists}, 200, nil
	}
	if list == "" {
		if req.writing {
			if err := editor.SetSongLiked(ctx, song, *req.Liked); err != nil {
				return nil, 502, err
			}
			return object{"liked": *req.Liked}, 200, nil
		}
		liked, err := editor.SongLiked(ctx, song)
		if err != nil {
			return nil, 502, err
		}
		return object{"liked": liked}, 200, nil
	}
	s := a.editsFor(member)
	s.mu.Lock()
	choices := s.choices[platform]
	s.mu.Unlock()
	if req.writing || choices.linked != *req.Linked || time.Now().After(choices.until) {
		var err error
		_, choices, err = a.saveLists(ctx, member, platform, *req.Linked)
		if err != nil {
			return nil, 502, err
		}
	}
	if choices.linked != *req.Linked || !choices.ids[req.List] {
		return nil, 403, errors.New("请选择这个账号自己创建的普通歌单")
	}
	if req.writing {
		if err := editor.AddToPlaylist(ctx, song, list); err != nil {
			return nil, 502, err
		}
		return object{"present": true}, 200, nil
	}
	present, err := editor.SongInPlaylist(ctx, song, list)
	if err != nil {
		return nil, 502, err
	}
	return object{"present": present}, 200, nil
}
