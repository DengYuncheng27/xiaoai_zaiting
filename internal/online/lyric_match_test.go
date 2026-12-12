package online

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestAlternateMatchesOnlyClosestStudioRecording(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Cookie") != "" {
			t.Error("a private session was sent to public lyrics")
		}
		switch r.URL.Path {
		case "/api/v3/song/detail":
			if r.FormValue("c") != `[{"id":42}]` {
				t.Error("original id")
			}
			w.Write([]byte(`{"code":200,"songs":[{"id":42,"name":"泡沫","ar":[{"name":"邓紫棋"}],"dt":259000}]}`))
		case "/api/cloudsearch/pc":
			if r.FormValue("s") != "泡沫 邓紫棋" {
				t.Error("wrong search")
			}
			w.Write([]byte(`{"code":200,"result":{"songs":[
           {"id":42,"name":"泡沫","ar":[{"name":"邓紫棋"}],"dt":259000},
           {"id":12,"name":"泡沫 (Live)","ar":[{"name":"邓紫棋"}],"dt":259000},
           {"id":13,"name":"泡沫","ar":[{"name":"邓紫棋"}],"al":{"name":"现场版"},"dt":259000},
           {"id":14,"name":"泡沫","ar":[{"name":"邓紫棋"},{"name":"合唱者"}],"dt":259000},
           {"id":15,"name":"泡沫","ar":[{"name":"另一位"}],"dt":259000},
           {"id":16,"name":"泡沫","ar":[{"name":"邓紫棋"}],"dt":257800},
           {"id":17,"name":"泡沫","ar":[{"name":"G.E.M.邓紫棋"}],"al":{"name":"精选集"},"dt":259080},
           {"id":18,"name":"泡沫 (重生版)","ar":[{"name":"邓紫棋"}],"dt":259000}
        ]}}`))
		case "/api/song/lyric":
			if r.URL.Query().Get("id") != "17" {
				t.Error("wrong recording")
			}
			w.Write([]byte(`{"code":200,"lrc":{"lyric":"[00:01.20]测试"}}`))
		default:
			t.Error("unexpected request")
		}
	}))
	defer s.Close()
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(s.URL)
	jar.SetCookies(u, []*http.Cookie{{Name: "test", Value: "private"}})
	client := s.Client()
	client.Jar = jar
	n := Netease{Base: s.URL, Client: client}
	n.ses.Cookie = "test=session"
	got, err := n.AlternateLyrics(t.Context(), 42)
	if err != nil || got.FromAlbum != "精选集" || got.Original == "" || calls.Load() != 3 {
		t.Fatal(got, err, calls.Load())
	}
}

func TestAlternateRejectsDurationAndVersionChanges(t *testing.T) {
	for _, song := range []Saved{{Title: "测试", Artist: "歌手"}, {Title: "测试", Artist: "歌手", Album: "Live 2024", DurationMS: 241000}, {Title: "测试 (伴奏)", Artist: "歌手", DurationMS: 241000}} {
		if studio(song) {
			t.Error("unsafe fallback", song)
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/song/detail":
			w.Write([]byte(`{"code":200,"songs":[{"id":42,"name":"青空","ar":[{"name":"甲"}],"dt":243001}]}`))
		case "/api/cloudsearch/pc":
			w.Write([]byte(`{"code":200,"result":{"songs":[{"id":16,"name":"青空","ar":[{"name":"甲"}],"dt":241500}]}}`))
		default:
			t.Error("must not look up an unrelated track")
		}
	}))
	defer s.Close()
	n := Netease{Base: s.URL, Client: s.Client()}
	got, err := n.AlternateLyrics(t.Context(), 42)
	if err != nil || got.Original != "" {
		t.Error(err, got)
	}
}

func TestLyricsRetryIsBounded(t *testing.T) {
	for _, code := range []int{503, 429, 403} {
		var count atomic.Int32
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if count.Add(1) == 1 {
				w.WriteHeader(code)
				return
			}
			w.Write([]byte(`{"code":200,"uncollected":true}`))
		}))
		n := Netease{Base: s.URL, Client: s.Client()}
		got, err := n.LyricsFor(t.Context(), 42)
		s.Close()
		if code == 503 {
			if err != nil || !got.CanMatch || count.Load() != 2 {
				t.Error(got, err, count.Load())
			}
		} else if err == nil || count.Load() != 1 || got.CanMatch {
			t.Error("must not retry platform refusal", code)
		}
	}
}
