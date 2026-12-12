package qq

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func collectionClient(t *testing.T, serve http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := "session-ref"
		if r.URL.Path == "/getSongInfo" {
			token = ""
			if r.URL.Query().Get("songmid") != sample {
				t.Error("unexpected song lookup")
			}
		}
		if r.Header.Get("X-Zaiting-QQ") != "1" || r.Header.Get("X-QQ-Session") != token ||
			r.Header.Get("Cookie") != "" || strings.Contains(r.RequestURI, "session-ref") {
			t.Error("unsafe session handling")
		}
		write := r.URL.Path == "/user/song/like" || r.URL.Path == "/user/playlist/tracks"
		if write {
			if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.URL.RawQuery != "" {
				t.Error("unsafe collection write")
			}
		} else if r.Method != "GET" {
			t.Error("unexpected method")
		}
		serve(w, r)
	}))
	t.Cleanup(srv.Close)
	c, err := Open(t.TempDir(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	c.saved.Token = "session-ref"
	return c
}

func checkPayload(t *testing.T, r *http.Request, expected string) {
	t.Helper()
	var got, want any
	data, err := io.ReadAll(r.Body)
	if err != nil || json.Unmarshal(data, &got) != nil || json.Unmarshal([]byte(expected), &want) != nil || !reflect.DeepEqual(got, want) {
		t.Error("unexpected request body")
	}
}

const detailBody = `{"response":{"songinfo":{"data":{"track_info":` + item + `}}}}`

func TestSongLiked(t *testing.T) {
	for _, tc := range []struct {
		status, id  string
		want, valid bool
	}{
		{"subscribed", sample, true, true},
		{"not-subscribed", sample, false, true},
		{"unknown", sample, false, false},
		{"subscribed", "another", false, false},
	} {
		c := collectionClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/user/subscription-status" || r.URL.Query().Get("type") != "song" || r.URL.Query().Get("ids") != sample {
				t.Error("expected a single MID status request")
			}
			fmt.Fprintf(w, `{"code":200,"type":"song","items":[{"id":%q,"status":%q}]}`, tc.id, tc.status)
		})
		if got, err := c.SongLiked(t.Context(), sample); got != tc.want || (err == nil) != tc.valid {
			t.Fatal(tc, got, err)
		}
	}
}

func TestSetSongLiked(t *testing.T) {
	for _, tc := range []struct {
		liked  bool
		status int
		body   string
		want   error
	}{
		{true, 200, `{"code":200,"liked":true}`, nil},
		{false, 200, `{"code":200,"liked":false}`, nil},
		{true, 200, `{"code":200,"liked":false}`, errUnconfirmed},
		{false, 200, `{"code":200}`, errUnconfirmed},
		{true, 200, `{"code":500,"liked":true}`, errUnconfirmed},
		{false, 401, `{"message":"session-ref"}`, ErrLogin},
		{true, 502, `{"message":"session-ref"}`, errUnconfirmed},
	} {
		var writes atomic.Int32
		c := collectionClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/getSongInfo":
				fmt.Fprint(w, detailBody)
			case "/user/song/like":
				writes.Add(1)
				checkPayload(t, r, fmt.Sprintf(`{"song":{"id":97773,"mid":%q,"type":0},"liked":%t}`, sample, tc.liked))
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			default:
				t.Error("unexpected route")
			}
		})
		err := c.SetSongLiked(t.Context(), sample, tc.liked)
		if !errors.Is(err, tc.want) || writes.Load() != 1 || c.Account().Expired != (tc.status == 401) {
			t.Fatal(tc.status, err, writes.Load())
		}
	}
}

func TestCollectionTargets(t *testing.T) {
	c, _ := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/playlist" {
			t.Error("unexpected request")
		}
		fmt.Fprint(w, `{"playlist":[
			{"tid":123,"dirId":5,"dirName":"普通"},
			{"tid":124,"dirId":201,"dirName":"我喜欢"},
			{"tid":125,"dirId":6,"dirType":2,"dirName":"收藏"},
			{"tid":126,"dirId":7,"dirType":1,"dirName":"特殊"},
			{"id":127,"dirId":8,"dirName":"缺少 tid"},
			{"tid":128,"dirId":200,"dirName":"系统"}]}`)
	})
	c.saved.Token = "session-ref"
	lists, err := c.lists(t.Context())
	if err != nil || len(lists) != 6 {
		t.Fatal(err, lists)
	}
	for _, list := range lists {
		if list.Editable != (list.ID == "123") {
			t.Fatal(list)
		}
	}
}

func TestAddToPlaylist(t *testing.T) {
	for _, tc := range []struct {
		result string
		pages  int32
		ok     bool
	}{
		{`"changed":true`, 0, true},
		{`"changed":false,"verification":{"status":"present"}`, 0, true},
		{`"changed":false,"verification":{"status":"absent"}`, 0, false},
		{`"changed":false,"verification":{"status":"unknown"}`, 2, true},
		{`"changed":false`, 0, false},
		{`"verification":{"status":"present"}`, 0, false},
	} {
		var writes, pages atomic.Int32
		c := collectionClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/getSongInfo":
				fmt.Fprint(w, detailBody)
			case "/user/playlist/tracks":
				writes.Add(1)
				checkPayload(t, r, `{"tid":"123","op":"add","songs":[{"id":97773,"type":0}]}`)
				fmt.Fprintf(w, `{"code":200,%s}`, tc.result)
			case "/user/playlist-detail":
				q := r.URL.Query()
				if q.Get("tid") != "123" || q.Get("limit") != "100" {
					t.Error("bad playlist request")
				}
				pages.Add(1)
				switch q.Get("offset") {
				case "0":
					fmt.Fprint(w, `{"code":200,"songs":[{"mid":"00000000000001"}],"more":true,"total":2}`)
				case "1":
					fmt.Fprintf(w, `{"code":200,"songs":[%s],"more":false,"total":2}`, item)
				default:
					t.Error("unexpected page")
				}
			default:
				t.Error("unexpected route")
			}
		})
		err := c.AddToPlaylist(t.Context(), sample, "123")
		if (err == nil) != tc.ok || writes.Load() != 1 || pages.Load() != tc.pages {
			t.Fatal(tc, err, writes.Load(), pages.Load())
		}
	}
}

func TestSongInPlaylistIncomplete(t *testing.T) {
	for _, tc := range []struct {
		page  string
		valid bool
	}{
		{`{"code":200,"songs":[],"more":false,"total":0}`, true},
		{`{"code":200,"songs":[{"mid":"00000000000001"}],"more":false,"total":1}`, true},
		{`{"code":200,"songs":[{}],"more":false,"total":1}`, false},
		{`{"code":200,"songs":[],"more":false,"total":2}`, false},
		{`{"code":200,"songs":[],"more":true,"total":2}`, false},
		{`{"code":200}`, false},
	} {
		c := collectionClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, tc.page) })
		if found, err := c.SongInPlaylist(t.Context(), sample, "123"); found || (err == nil) != tc.valid {
			t.Fatal(tc, err)
		}
	}
}

func TestSongInPlaylistStopsOnRepeatedPages(t *testing.T) {
	var pages atomic.Int32
	c := collectionClient(t, func(w http.ResponseWriter, r *http.Request) {
		pages.Add(1)
		fmt.Fprint(w, `{"code":200,"songs":[{"mid":"00000000000001"}],"more":true,"total":10000}`)
	})
	found, err := c.SongInPlaylist(t.Context(), sample, "123")
	if found || err == nil || pages.Load() != 2 {
		t.Fatal(found, err, pages.Load())
	}
}

func TestWriteRejectsUnverifiedTrack(t *testing.T) {
	for _, row := range []string{
		strings.Replace(item, sample, "00000000000001", 1),
		strings.Replace(item, "97773", "0", 1),
		strings.Replace(item, "97773", "9007199254740993", 1),
	} {
		c := collectionClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/getSongInfo" {
				t.Error("attempted edit with unverified ID")
			}
			fmt.Fprint(w, strings.Replace(detailBody, item, row, 1))
		})
		if err := c.AddToPlaylist(t.Context(), sample, "123"); err == nil {
			t.Fatal("accepted unverified track")
		}
	}
}

func TestWritesRequireStableSessionAndIDs(t *testing.T) {
	var c *Client
	c = collectionClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/getSongInfo" {
			t.Error("unexpected write after session change")
		}
		c.mu.Lock()
		c.saved.Token = "new-ref"
		c.mu.Unlock()
		fmt.Fprint(w, detailBody)
	})
	ctx := t.Context()
	if err := c.AddToPlaylist(ctx, sample, "123"); !errors.Is(err, ErrLogin) {
		t.Fatal(err)
	}
	c = collectionClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected network access") })
	for _, list := range []string{"0", "01", "liked", "qq:123", "1234567891234567"} {
		if c.AddToPlaylist(ctx, sample, list) == nil {
			t.Fatal(list)
		}
	}
	if c.SetSongLiked(ctx, "qq:"+sample, true) == nil {
		t.Fatal("accepted qualified MID")
	}
	c.readOnly = true
	if c.SetSongLiked(ctx, sample, true) == nil || c.AddToPlaylist(ctx, sample, "123") == nil {
		t.Fatal("accepted read-only write")
	}
}
