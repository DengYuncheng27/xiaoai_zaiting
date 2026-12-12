package home

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"zaiting/internal/online"
)

func TestReadingRoutes(t *testing.T) {
	a, e := New(Config{Origin: origin, Dir: t.TempDir()})
	if e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{"lyrics?id=1", "lyrics/words?id=1", "comments?id=1"} {
		if got := request(t, a, path, "", ""); got.Code != 401 {
			t.Fatal(got.Code)
		}
	}
	d, e := New(Config{Origin: origin, Demo: true})
	if e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{"lyrics?id=-1", "lyrics/words?id=001", "lyrics/words?id=1&match=1", "lyrics/words?id=qq:invalid", "comments?id=x", "comments?id=2&sort=bogus", "comments?id=2&offset=5001", "lyrics?id=12%26x=1", "comments?id=0", "lyrics?id=1&match=true", "comments?id=1&match=1"} {
		if got := request(t, d, path, "", ""); got.Code != 400 {
			t.Fatal(path, got.Code)
		}
	}
	for path, expect := range map[string]string{"lyrics?id=4": "[00:00.00]", "lyrics/words?id=4": "{}", "comments?id=4&sort=hot": `"next":4`, "comments?id=4&sort=new&offset=4": "岛屿邮局"} {
		got := request(t, d, path, "", "")
		if got.Code != 200 || !strings.Contains(got.Body.String(), expect) {
			t.Fatal(path, got.Code)
		}
	}
}

func TestReadingCoalescesConcurrentRequests(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			time.Sleep(12 * time.Millisecond)
		}
		w.Write([]byte(`{"code":200,"nolyric":true}`))
	}))
	defer s.Close()
	c := readingCache{source: &online.Netease{Base: s.URL, Client: s.Client()}}
	var wg sync.WaitGroup
	for range 18 {
		wg.Go(func() {
			v, e := c.get(t.Context(), readingKey{id: 100, sort: "lyrics"})
			if e != nil || !v.(online.Lyrics).Instrumental {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	for i := range 55 {
		if _, err := c.get(t.Context(), readingKey{id: int64(i + 1), sort: "lyrics"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.pages) > 48 || c.active != 0 {
		t.Fatal("cache not bounded")
	}
}

func TestMatchRequiresConfirmedMissingLyrics(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/song/lyric" {
			t.Errorf("unexpected alternate request %s", r.URL.Path)
		}
		switch r.URL.Query().Get("id") {
		case "1":
			// A matching version tells NetEase we already have this body.
			if r.URL.Query().Get("lv") == "1" {
				w.Write([]byte(`{"code":200,"lrc":{"version":1,"lyric":""}}`))
				return
			}
			w.Write([]byte(`{"code":200,"lrc":{"version":1,"lyric":"[00:03]原版"}}`))
		case "2":
			w.Write([]byte(`{"code":200,"nolyric":true}`))
		case "3":
			w.Write([]byte(`{"code":200,"uncollected":true}`))
		case "4":
			w.Write([]byte(`{"code":200}`))
		}
	}))
	defer s.Close()
	a := &App{readings: readingCache{source: &online.Netease{Base: s.URL, Client: s.Client()}}}
	for _, path := range []string{"1", "1&match=1", "2&match=1", "3", "4&match=1"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/lyrics?id="+path, nil)
		v, status, e := a.readingAPI(req)
		if path[0] == '4' {
			if status != 502 || e == nil {
				t.Error("invalid response is not missing lyrics")
			}
			continue
		}
		if status != 200 || e != nil || v.(online.Lyrics).CanMatch != (path == "3") {
			t.Error(path, v, status, e)
		} else if path[0] == '1' && v.(online.Lyrics).Original != "[00:03]原版" {
			t.Error("version 1 should return the original lyrics without an alternate search")
		}
	}
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
}
