package online

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDiscoverySourcesCoalesceAndExpire(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Cookie") != "MUSIC_U=test" {
			t.Error("invalid authentication")
			return
		}
		const song = `{"id":45,"name":"标题","dt":218000,"ar":[{"name":"歌手"}],"al":{"name":"专辑"}}`
		switch r.URL.Path {
		case "/api/nuser/account/get":
			calls.Add(1)
			fmt.Fprint(w, `{"code":200,"profile":{"userId":999}}`)
		case "/api/v1/play/record":
			if r.FormValue("uid") != "999" {
				t.Error("wrong profile")
			}
			if r.FormValue("type") == "0" {
				fmt.Fprint(w, `{"code":200,"allData":[{"song":`+song+`,"playCount":23},{"song":`+song+`,"playCount":1}]}`)
			} else {
				fmt.Fprint(w, `{"code":200,"weekData":[{"song":`+song+`,"playCount":1}]}`)
			}
		case "/api/play-record/song/list":
			fmt.Fprint(w, `{"code":200,"data":{"list":[{"data":{"id":45},"playTime":1700000001000},{"resourceId":"45","playTime":1700000000000},{"resourceId":"50","playTime":0}]}}`)
		case "/api/user/playlist":
			fmt.Fprint(w, `{"code":200,"playlist":[{"id":888,"specialType":5}]}`)
		case "/api/v6/playlist/detail":
			switch r.FormValue("id") {
			case "888":
				fmt.Fprint(w, `{"code":200,"playlist":{"id":888,"name":"喜欢","tracks":[`+song+`]}}`)
			case "3136952023":
				fmt.Fprint(w, `{"code":200,"playlist":{"id":3136952023,"name":"私人雷达 · 今日","tracks":[`+song+`],"trackIds":[{"id":46},{"id":45}]}}`)
			default:
				t.Error("unknown playlist")
			}
		case "/api/v3/song/detail":
			fmt.Fprint(w, `{"code":200,"songs":[{"id":46,"name":"雷达","dt":218000,"ar":[{"name":"歌手"}]}]}`)
		case "/api/playmode/intelligence/list":
			if r.FormValue("playlistId") != "888" || r.FormValue("songId") != "45" {
				t.Error("wrong seed")
			}
			fmt.Fprint(w, `{"code":200,"data":[{"songInfo":`+song+`},{"recommended":true,"songInfo":`+song+`}]}`)
		case "/api/v1/radio/get":
			fmt.Fprint(w, `{"code":200,"data":[{"id":99,"duration":91000,"name":"漫游","artists":[{"name":"歌手"}],"album":{"name":"旧格式"}}]}`)
		case "/api/v3/discovery/recommend/songs":
			http.Error(w, "", 500)
		default:
			t.Errorf("unexpected discovery endpoint %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	n := &Netease{Client: srv.Client(), Base: srv.URL}
	if _, e := n.Discover(t.Context()); !errors.Is(e, ErrNotSigned) {
		t.Fatal(e)
	}
	n.ses = neteaseSession{Cookie: "MUSIC_U=test", LinkedMS: 99}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			p, e := n.Discover(t.Context())
			if e != nil {
				t.Error(e)
				return
			}
			if len(p.Top) != 1 || len(p.Week) != 1 || len(p.Liked) != 1 || len(p.Heart) != 1 || len(p.Daily) != 0 || len(p.Recent) != 1 || p.Recent["45"] != 1700000001000 || len(p.Radar) != 2 || p.Radar[0].ID != "46" || len(p.FM) != 1 || p.FM[0].Artist != "歌手" || p.FM[0].DurationMS != 91000 || p.FM[0].Album != "旧格式" {
				t.Errorf("invalid pool %+v", p)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal("concurrent requests fetched duplicate snapshots", calls.Load())
	}
	n.discovery.until = time.Now().Add(-time.Second)
	if _, e := n.Discover(t.Context()); e != nil || calls.Load() != 2 {
		t.Fatal("expired cache", e)
	}
	if e := n.Logout(t.Context()); e != nil || n.discovery.pool != nil {
		t.Fatal("stale pool after logout")
	}
}

func TestDiscoveryChangeAccountWhileReading(t *testing.T) {
	in, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/nuser/account/get" {
			close(in)
			<-release
		}
		fmt.Fprint(w, `{"code":200,"data":{"dailySongs":[{"id":1,"name":"one"}]}}`)
	}))
	defer srv.Close()
	n := &Netease{Base: srv.URL, Client: srv.Client(), ses: neteaseSession{Cookie: "MUSIC_U=old", LinkedMS: 123}}
	result := make(chan error, 1)
	go func() { _, e := n.Discover(t.Context()); result <- e }()
	<-in
	stop, cancel := context.WithCancel(t.Context())
	cancel()
	_, e := n.Discover(stop)
	n.mu.Lock()
	n.ses = neteaseSession{Cookie: "MUSIC_U=next", LinkedMS: 234}
	n.mu.Unlock()
	close(release)
	if !errors.Is(e, context.Canceled) || !errors.Is(<-result, ErrNotSigned) || n.discovery.pool != nil {
		t.Fatal("reused the wrong session")
	}
}

func TestFullTracksKeepsOnlySupportedCompleteResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != neteaseURL || r.FormValue("ids") != "[11,12,13,14,15,16]" || r.Header.Get("Cookie") != "MUSIC_U=stub; os=pc" {
			t.Error("unexpected batch")
		}
		fmt.Fprint(w, `{"code":200,"data":[
   {"id":16,"url":"https://m.music.126.net/end.mp3","type":"mp3","freeTrialInfo":null},
   {"id":15,"url":"https://other.invalid/wrong.mp3","type":"mp3"},
   {"id":14,"url":"https://m.music.126.net/preview.mp3","freeTrialInfo":{"start":0}},
   {"id":13,"url":"https://m.music.126.net/file.flac","type":"flac"},
   {"id":12,"url":"","code":403}]}`)
	}))
	defer srv.Close()
	n := &Netease{Base: srv.URL, Client: srv.Client(), ses: neteaseSession{Cookie: "MUSIC_U=stub"}}
	ok, e := n.FullTracks(t.Context(), []string{"11", "12", "13", "14", "15", "16"})
	if e != nil || len(ok) != 1 || !ok["16"] {
		t.Fatal(ok, e)
	}
	if _, e = n.FullTracks(t.Context(), []string{"qq:other"}); !errors.Is(e, ErrEmpty) {
		t.Fatal("foreign track sent")
	}
}
