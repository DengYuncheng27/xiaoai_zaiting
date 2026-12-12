package qq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zaiting/internal/music"
	"zaiting/internal/online"
)

const sample = "0039MnYb0qxYhV"
const item = `{"mid":"0039MnYb0qxYhV","title":"晴天","id":"97773","singer":[{"name":"周杰伦"}],"album":{"mid":"0025NhlN2yWrP4","name":"专辑"},"interval":268,"pay":{"pay_play":1}}`

func mock(t *testing.T, h http.HandlerFunc) (*Client, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Zaiting-QQ") != "1" || r.Header.Get("Cookie") != "" || r.Method != "GET" {
			t.Error("unsafe service request")
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	c, e := Open(dir, srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	return c, dir
}
func TestLoginSession(t *testing.T) {
	ctx := t.Context()
	index := 0
	c, dir := mock(t, func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("X-QQ-Session")
		if !strings.HasPrefix(r.URL.Path, "/login/qr/") && auth != "mock-ref" {
			t.Error("missing household session")
		}
		switch r.URL.Path {
		case "/login/qr/key":
			if r.URL.Query().Get("channel") != "qqmusic" {
				t.Error("wrong channel")
			}
			fmt.Fprint(w, `{"data":{"unikey":"qr-id"}}`)
		case "/login/qr/create":
			fmt.Fprint(w, `{"data":{"qrimg":"data:image/png;base64,iVBORw0KGgo="}}`)
		case "/login/qr/check":
			index++
			fmt.Fprintf(w, `{"code":%d,"cookie":"qqmusic_session=mock-ref"}`, 800+index)
		case "/login/status":
			fmt.Fprint(w, `{"data":{"profile":{"nickname":"name"}}}`)
		case "/user/vip":
			fmt.Fprint(w, `{"vipLevel":"super"}`)
		case "/user/daily-songs":
			w.WriteHeader(401)
		case "/logout", "/login/qr/cancel":
			fmt.Fprint(w, "{}")
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	})
	if _, e := c.Start(ctx); e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{online.QRWaiting, online.QRScanned, online.QRDone} {
		if state, e := c.QR(ctx); e != nil || state != want {
			t.Fatal(state, e)
		}
	}
	if a := c.Account(); !a.Linked || !a.VIP || a.Name != "name" {
		t.Fatal(a)
	}
	b, _ := json.Marshal(c.Account())
	if strings.Contains(string(b), "mock-ref") {
		t.Fatal("leaked session")
	}
	reload, e := Open(dir, c.addr)
	if e != nil || !reload.Account().Linked {
		t.Fatal("session lost")
	}
	if _, e := reload.Browse(ctx, "", "daily", ""); !errors.Is(e, ErrLogin) || !reload.Account().Expired {
		t.Fatal("expiry", e)
	}
	if e := reload.Logout(ctx); e != nil || reload.Account().Linked {
		t.Fatal("logout", e)
	}
	if _, e = reload.Start(ctx); e != nil {
		t.Fatal(e)
	}
	reload.Cancel(ctx)
	if _, e := reload.QR(ctx); !errors.Is(e, online.ErrNoQR) {
		t.Fatal("cancel", e)
	}
}

func TestFullAudioOnly(t *testing.T) {
	for _, tc := range []struct {
		label, body string
		want        error
	}{
		{"full", `{"error":false,"url":"http://isure.stream.qqmusic.qq.com/full","source":{"kind":"full"}}`, nil},
		{"preview", `{"preview":true,"url":"https://isure.stream.qqmusic.qq.com/part","source":{"kind":"preview"}}`, online.ErrTrial},
		{"missing", `{"error":"没有整曲","source":{"kind":"unavailable"}}`, online.ErrNoAudio},
		{"membership", `{"error":"unavailable","source":{"kind":"full"},"restriction":{"hint":{"key":"playback.maybe-membership"}}}`, online.ErrNoAudio},
		{"wrong-codec", `{"url":"https://isure.stream.qqmusic.qq.com/file","source":{"kind":"full","codec":"flac"}}`, online.ErrNoAudio},
		{"trial-flag", `{"url":"https://isure.stream.qqmusic.qq.com/file","source":{"kind":"full","trial":{"durationMs":30000}}}`, online.ErrTrial},
		{"unclear", `{"url":"https://isure.stream.qqmusic.qq.com/file"}`, online.ErrNoAudio},
		{"untrusted", `{"url":"https://isure.stream.qqmusic.qq.com.evil.invalid/file","source":{"kind":"full"}}`, online.ErrNoAudio},
		{"mixed", `{"url":"https://m8.music.126.net/full","source":{"kind":"full"}}`, online.ErrNoAudio},
	} {
		t.Run(tc.label, func(t *testing.T) {
			c, _ := mock(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/getMusicPlay/"+sample || r.Header.Get("X-QQ-Session") == "" {
					t.Error("invalid request")
				}
				body := tc.body
				if r.URL.Query().Get("quality") == "320" {
					body = `{"error":"not available"}`
				}
				fmt.Fprintf(w, `{"data":{"playUrl":{"%s":%s}}}`, sample, body)
			})
			c.saved = session{Token: "test"}
			u, e := c.Resolve(t.Context(), music.Song{ID: sample})
			if tc.label == "membership" && (e == nil || !strings.Contains(e.Error(), "可能需要会员")) {
				t.Fatal("lost restriction hint")
			}
			if !errors.Is(e, tc.want) || e == nil && u != "https://isure.stream.qqmusic.qq.com/full" || e != nil && u != "" {
				t.Fatal(e)
			}
		})
	}
}
func TestCatalogAndPublicText(t *testing.T) {
	c, _ := mock(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/search":
			fmt.Fprintf(w, `{"items":[%s]}`, item)
		case "/user/daily-songs":
			fmt.Fprintf(w, `{"songs":[%s]}`, item)
		case "/user/liked-songs":
			fmt.Fprintf(w, `{"songs":[{"type":5,"mid":"","interval":0,"title":"不可读取"},%s]}`, item)
		case "/user/playlist":
			fmt.Fprint(w, `{"playlist":[{"dirId":201,"dirName":"我喜欢"},{"tid":12345678,"dirId":3,"dirName":"自建","songCnt":1},{"tid":87654321,"dirType":2,"dirName":"收藏"}]}`)
		case "/user/playlist-detail":
			if q.Get("tid") != "12345678" {
				t.Error("playlist id")
			}
			fmt.Fprintf(w, `{"songs":[%s]}`, item)
		case "/getSongListDetail":
			fmt.Fprintf(w, `{"response":{"cdlist":[{"songlist":[%s]}]}}`, item)
		case "/getSongInfo", "/getLyric", "/comment/list":
			if r.Header.Get("X-QQ-Session") != "" {
				t.Error("sent session with public metadata")
			}
			switch r.URL.Path {
			case "/getSongInfo":
				fmt.Fprintf(w, `{"response":{"songinfo":{"data":{"track_info":%s}}}}`, item)
			case "/getLyric":
				fmt.Fprint(w, `{"response":{"lyric":"[00:01.00]文本","trans":"[00:01.00]翻译"}}`)
			case "/comment/list":
				if q.Get("id") != "97773" {
					t.Error("numeric id")
				}
				if q.Get("page") == "1" && q.Get("cursor") != "opaque+/?=" {
					t.Error("cursor")
				}
				fmt.Fprint(w, `{"code":200,"nextCursor":"opaque+/?=","data":{"comment":{"commenttotal":2,"commentlist":[{"rootcommentid":"12","rootcommentcontent":"内容","nick":"名字","time":7,"praisenum":3}]}}}`)
			}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	c.saved = session{Token: "test"}
	ctx := t.Context()
	for _, tc := range [][2]string{{"daily", ""}, {"search", "晴天"}, {"song", sample}, {"liked", ""}, {"playlist", "12345678"}, {"playlist", "87654321"}, {"named", "自建"}} {
		l, e := c.Browse(ctx, "", tc[0], tc[1])
		if e != nil || len(l.Songs) != 1 {
			t.Fatal(tc, l, e)
		}
		if (tc[0] == "liked") != (l.Omitted == 1) {
			t.Fatal("unexpected omitted count", tc, l.Omitted)
		}
		s := l.Songs[0]
		if s.ID != sample || s.Title != "晴天" || s.Artist != "周杰伦" || s.Cover == "" || s.DurationMS != 268000 || !s.Member {
			t.Fatal(s)
		}
	}
	if _, e := c.Browse(ctx, "", "playlist", "99999"); e == nil {
		t.Fatal("accepted unlisted playlist")
	}
	if l, e := c.Lyrics(ctx, sample); e != nil || l.Original == "" || l.Translation == "" {
		t.Fatal(l, e)
	}
	d, e := c.Comments(ctx, sample, false, 0)
	if e != nil || d.Next != 1 || len(d.Items) != 1 || d.Items[0].Time != 7000 {
		t.Fatal(d, e)
	}
	d, e = c.Comments(ctx, sample, false, 1)
	if e != nil || d.Next != 0 {
		t.Fatal(d, e)
	}
}
func TestRestrictedService(t *testing.T) {
	for _, endpoint := range []string{"http://localhost:3200", "https://127.0.0.1:1234", "http://example.invalid:80", "http://127.0.0.1:80/path", "http://user@127.0.0.1:80"} {
		if _, e := Open("", endpoint); e == nil {
			t.Fatal("accepted", endpoint)
		}
	}
	c, _ := mock(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "https://example.invalid/", 302) })
	if _, err := c.Start(context.Background()); !errors.Is(err, ErrRequest) {
		t.Fatal("followed redirect")
	}
}
