package home

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"zaiting/internal/online"
	"zaiting/internal/player"
)

type readingKey struct {
	id     int64
	sort   string
	offset int
}
type readingPage struct {
	result any
	expiry time.Time
	ready  chan struct{}
	err    error
}
type readingCache struct {
	mu     sync.Mutex
	pages  map[readingKey]*readingPage
	active int
	source *online.Netease
}

// Only account-independent text enters this bounded, in-memory cache.
// Coalesce simultaneous readers without blocking the audio or state API.
func (c *readingCache) get(ctx context.Context, k readingKey) (any, error) {
	c.mu.Lock()
	if c.pages == nil {
		c.pages = make(map[readingKey]*readingPage)
		if c.source == nil {
			c.source = &online.Netease{Client: &http.Client{Timeout: 8 * time.Second}}
		}
	}
	now := time.Now()
	if p := c.pages[k]; p != nil && (p.expiry.IsZero() || now.Before(p.expiry)) {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-p.ready:
			return p.result, p.err
		}
	}
	if c.active >= 4 {
		c.mu.Unlock()
		return nil, online.ErrLimited
	}
	var first readingKey
	var earliest time.Time
	for key, page := range c.pages {
		if page.expiry.IsZero() {
			continue
		}
		if now.After(page.expiry) {
			delete(c.pages, key)
			continue
		}
		if earliest.IsZero() || page.expiry.Before(earliest) {
			earliest = page.expiry
			first = key
		}
	}
	if len(c.pages) >= 48 {
		delete(c.pages, first)
	}
	p := &readingPage{ready: make(chan struct{})}
	c.pages[k] = p
	c.active++
	c.mu.Unlock()
	// Shared reads survive the tab that initiated them, for at most 8 seconds.
	req, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	ttl := 20 * time.Second
	if k.sort == "lyrics" {
		ttl = 15 * time.Minute
		p.result, p.err = c.source.LyricsFor(req, k.id)
	} else if k.sort == "match" {
		ttl = 2 * time.Minute
		p.result, p.err = c.source.AlternateLyrics(req, k.id)
	} else {
		if k.sort == "hot" {
			ttl = 2 * time.Minute
		}
		p.result, p.err = c.source.CommentsFor(req, k.id, k.sort == "hot", k.offset)
	}
	c.mu.Lock()
	if p.err != nil {
		ttl = 2 * time.Second
	}
	p.expiry = time.Now().Add(ttl)
	close(p.ready)
	c.active--
	c.mu.Unlock()
	return p.result, p.err
}

func (a *App) readingAPI(r *http.Request) (any, int, error) {
	params := r.URL.Query()
	raw := params.Get("id")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
		return nil, 400, player.ErrInvalid
	}
	k := readingKey{id: id, sort: "lyrics"}
	match := params.Get("match")
	if match != "" && (match != "1" || r.URL.Path != "/api/lyrics") {
		return nil, 400, player.ErrInvalid
	}
	if r.URL.Path == "/api/comments" {
		k.sort = params.Get("sort")
		if k.sort == "" {
			k.sort = "hot"
		}
		if k.sort != "hot" && k.sort != "new" {
			return nil, 400, player.ErrInvalid
		}
		if s := params.Get("offset"); s != "" {
			k.offset, err = strconv.Atoi(s)
			if err != nil || k.offset < 0 || k.offset > 5000 {
				return nil, 400, player.ErrInvalid
			}
		}
	}
	if a.cfg.Demo {
		if _, err = a.lib.Browse(r.Context(), "", "song", raw); err != nil {
			return nil, 404, err
		}
		return demoReading(k), 200, nil
	}
	v, err := a.readings.get(r.Context(), k)
	if match == "1" && err == nil && v.(online.Lyrics).CanMatch {
		k.sort = "match"
		v, err = a.readings.get(r.Context(), k)
	}
	if errors.Is(err, online.ErrLimited) {
		return nil, 429, err
	}
	if err != nil {
		return nil, 502, online.ErrReading
	}
	return v, 200, nil
}

// Original sample text for layout, scrolling, seeking and pagination tests.
func demoReading(k readingKey) any {
	if k.sort == "lyrics" {
		lines := []string{"一盏灯亮在街角", "晚风把云吹得很慢", "窗台上晾着阳光", "唱片转到这一段", "穿过安静的巷口", "等一辆晚归的车", "有人在远处轻轻地唱", "夜色就落在肩膀"}
		var lrc, translation strings.Builder
		for i := 0; i < 86; i++ {
			t := i * 4
			fmt.Fprintf(&lrc, "[%02d:%02d.00]%s\n", t/60, t%60, lines[i%len(lines)])
			if i%8 == 0 {
				fmt.Fprintf(&translation, "[%02d:%02d.00]A light comes on at the corner\n", t/60, t%60)
			}
		}
		return online.Lyrics{Original: lrc.String(), Translation: translation.String()}
	}
	list := online.Discussion{Items: []online.Comment{}, Total: 8}
	if k.offset >= 8 {
		return list
	}
	for i := k.offset; i < min(k.offset+4, 8); i++ {
		idx := i
		if k.sort == "new" {
			idx = 7 - i
		}
		item := online.Comment{ID: strconv.Itoa(idx + 1), Name: []string{"白桃汽水", "南桥", "迟夏", "岛屿邮局", "小树", "山风", "木棉", "拾光"}[idx],
			Text: []string{"每次听到前奏，都想起放学路上那家唱片店。", "把耳机分给朋友的那个夏天，好像一下子又回来了。", "今天终于搬进了新家，第一首就放了这首。", "留一盏小灯，和窗外的雨一起听。", "散步刚好走完一圈。", "在回家的车上，错过了一站。", "很喜欢这段安静的间奏。", "这么多年，还是会在这里跟着哼。"}[idx], Likes: int64((8 - idx) * (8 - idx) * 21), Time: 1735689600000 + int64(idx)*86400000}
		if idx == 3 {
			item.Reply = "小树　下雨的晚上也很适合听歌。"
		}
		list.Items = append(list.Items, item)
	}
	if k.offset+len(list.Items) < 8 {
		list.Next = k.offset + len(list.Items)
	}
	return list
}
