package online

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Discovery is read-only source material, never returned to a web client.
// Recent holds the latest known play time, not the list of all plays.
type Discovery struct {
	Top, Week, Liked        []Saved
	Radar, Heart, FM, Daily []Saved
	Recent                  map[string]int64
}

type discoveryCache struct {
	stamp   int64
	until   time.Time
	pool    *Discovery
	pending chan struct{}
}

// Share a cold read across speakers, not the resulting queue. Take a private
// snapshot of the login so one lookup can't span two household accounts.
func (n *Netease) Discover(ctx context.Context) (*Discovery, error) {
	for {
		n.mu.Lock()
		session := n.ses
		if session.Cookie == "" || session.Expired {
			n.mu.Unlock()
			return nil, ErrNotSigned
		}
		if n.discovery.stamp == session.LinkedMS {
			if p := n.discovery.pool; p != nil && time.Now().Before(n.discovery.until) {
				n.mu.Unlock()
				return p, nil
			}
			if done := n.discovery.pending; done != nil {
				n.mu.Unlock()
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-done:
					continue
				}
			}
		}
		done := make(chan struct{})
		n.discovery = discoveryCache{stamp: session.LinkedMS, pending: done}
		n.mu.Unlock()
		reader := &Netease{Client: n.Client, Base: n.Base, ses: session}
		pool, err := reader.fetchDiscovery(ctx)
		n.mu.Lock()
		if n.discovery.pending == done {
			n.discovery.pending = nil
			if session.Cookie != n.ses.Cookie || session.LinkedMS != n.ses.LinkedMS || n.ses.Expired {
				err = ErrNotSigned
			} else if err == nil {
				ttl := 20 * time.Minute
				if len(pool.Top)+len(pool.Liked) == 0 || len(pool.Radar)+len(pool.Heart)+len(pool.Daily) == 0 {
					ttl = time.Minute
				}
				n.discovery.pool, n.discovery.until = pool, time.Now().Add(ttl)
			}
		} else {
			err = ErrNotSigned
		}
		close(done)
		n.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return pool, nil
	}
}

// The radio feed and some older history entries use the long field names.
type discoverySong struct {
	neteaseSong
	Duration int64
	Artists  []struct {
		Name string `json:"name"`
	}
	Album struct {
		Name text   `json:"name"`
		Pic  string `json:"picUrl"`
	}
}

func (s discoverySong) track() Saved {
	if s.Dt == 0 {
		s.Dt = s.Duration
	}
	if len(s.Ar) == 0 {
		s.Ar = s.Artists
	}
	if s.Al.Name == "" {
		s.Al = s.Album
	}
	return s.saved()
}

func (n *Netease) fetchDiscovery(parent context.Context) (*Discovery, error) {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	pool := &Discovery{Recent: map[string]int64{}}
	cookie := n.cookie()
	// Limit fan-out; sources fail independently. Never wait indefinitely for
	// the optional radio and heart recommendations before starting playback.
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	run := func(fn func()) {
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				fn()
			case <-ctx.Done():
			}
		})
	}
	get := func(path string, form url.Values, out any) bool {
		_, e := n.post(ctx, path, form, cookie, out)
		if errors.Is(e, ErrLimited) {
			cancel()
		}
		return e == nil
	}
	run(func() {
		var r struct {
			Code int
			Data struct {
				List []struct {
					PlayTime   int64
					Data       struct{ ID int64 }
					ResourceID text
				}
			}
		}
		if !get("/api/play-record/song/list", url.Values{"limit": {"300"}}, &r) || r.Code != 200 {
			return
		}
		for _, v := range r.Data.List {
			id := v.Data.ID
			if id == 0 {
				id, _ = strconv.ParseInt(string(v.ResourceID), 10, 64)
			}
			k := strconv.FormatInt(id, 10)
			if id > 0 && v.PlayTime > 946684800000 && v.PlayTime > pool.Recent[k] {
				pool.Recent[k] = v.PlayTime
			}
		}
	})
	run(func() {
		// This account-specific playlist can include a subtitle in its name.
		const radarID = "3136952023"
		l, e := n.Playlist(ctx, radarID)
		if e == nil && (l.ID == radarID || strings.Contains(l.Name, "私人雷达")) {
			pool.Radar = l.Songs
		}
	})
	var user struct {
		Code    int
		Profile struct{ UserID int64 }
	}
	if get("/api/nuser/account/get", nil, &user) && user.Code == 200 && user.Profile.UserID > 0 {
		uid := strconv.FormatInt(user.Profile.UserID, 10)
		run(func() { pool.Top = n.rank(ctx, uid, "0") })
		run(func() { pool.Week = n.rank(ctx, uid, "1") })
		run(func() {
			lists, e := n.playlists(ctx, cookie, uid)
			if e != nil {
				return
			}
			for _, list := range lists {
				if !list.Liked {
					continue
				}
				l, e := n.Playlist(ctx, list.ID)
				if e != nil || len(l.Songs) == 0 {
					return
				}
				pool.Liked = l.Songs
				seed := l.Songs[rand.IntN(len(l.Songs))].ID
				var r struct {
					Code int
					Data []struct {
						Recommended bool
						SongInfo    discoverySong
					}
				}
				if get("/api/playmode/intelligence/list", url.Values{"songId": {seed}, "playlistId": {list.ID}, "startMusicId": {seed}, "type": {"fromPlayOne"}, "count": {"1"}}, &r) && r.Code == 200 {
					for _, row := range r.Data {
						if row.Recommended && row.SongInfo.ID > 0 {
							pool.Heart = append(pool.Heart, row.SongInfo.track())
						}
					}
				}
				return
			}
		})
	} else if user.Code == 301 || user.Code == 401 {
		cancel()
		wg.Wait()
		return nil, ErrNotSigned
	}
	run(func() { pool.Daily, _ = n.Daily(ctx) })
	run(func() {
		var r struct {
			Code int
			Data []discoverySong
		}
		if get("/api/v1/radio/get", url.Values{"mode": {"FAMILIAR"}, "limit": {"3"}}, &r) && r.Code == 200 {
			for _, s := range r.Data {
				if s.ID > 0 {
					pool.FM = append(pool.FM, s.track())
				}
			}
		}
	})
	wg.Wait()
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if len(pool.Top)+len(pool.Week)+len(pool.Liked)+len(pool.Radar)+len(pool.Heart)+len(pool.FM)+len(pool.Daily) == 0 {
		return nil, ErrEmpty
	}
	return pool, nil
}

func (n *Netease) rank(ctx context.Context, uid, kind string) []Saved {
	type row struct {
		Song      discoverySong
		PlayCount int
	}
	var r struct {
		Code              int
		AllData, WeekData []row
	}
	if _, e := n.post(ctx, "/api/v1/play/record", url.Values{"uid": {uid}, "type": {kind}}, n.cookie(), &r); e != nil || r.Code != 200 {
		return nil
	}
	rows := r.AllData
	if kind == "1" {
		rows = r.WeekData
	}
	var result []Saved
	for _, v := range rows {
		if v.Song.ID > 0 && (kind == "1" || v.PlayCount >= 2) {
			result = append(result, v.Song.track())
		}
	}
	return result
}

// FullTracks checks only the shortlist. The URLs expire, so discard them
// here and keep the existing exact checks immediately before device handoff.
func (n *Netease) FullTracks(ctx context.Context, ids []string) (map[string]bool, error) {
	cookie := n.cookie()
	if cookie == "" {
		return nil, ErrNotSigned
	}
	if len(ids) == 0 || len(ids) > 40 {
		return nil, ErrEmpty
	}
	var numbers []int64
	for _, id := range ids {
		num, e := strconv.ParseInt(id, 10, 64)
		if e != nil || num <= 0 {
			return nil, ErrEmpty
		}
		numbers = append(numbers, num)
	}
	b, _ := json.Marshal(numbers)
	var r struct {
		Code int
		Data []struct {
			ID        int64
			URL, Type string
			Trial     json.RawMessage `json:"freeTrialInfo"`
		}
	}
	_, e := n.post(ctx, neteaseURL, url.Values{"ids": {string(b)}, "level": {"exhigh"}, "encodeType": {"mp3"}, "br": {"320000"}}, cookie+"; os=pc", &r)
	if e != nil {
		return nil, e
	}
	if r.Code != 200 {
		return nil, httpError(r.Code)
	}
	full := map[string]bool{}
	for _, v := range r.Data {
		if len(v.Trial) > 0 && string(v.Trial) != "null" || v.Type != "" && !strings.EqualFold(v.Type, "mp3") {
			continue
		}
		u, err := url.Parse(v.URL)
		if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Port() == "" && u.User == nil && (strings.HasSuffix(u.Hostname(), ".music.126.net") || neteaseHost(u.Hostname())) {
			full[strconv.FormatInt(v.ID, 10)] = true
		}
	}
	return full, nil
}
