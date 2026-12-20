package online

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Each operation must use the original session and exactly the expected
// sequence. In particular a failed write must never be submitted twice.
type collectionStep struct {
	path, body string
}

func collectionServer(t *testing.T, steps ...collectionStep) *Netease {
	t.Helper()
	return collectionServerOps(t, nil, steps...)
}

func collectionServerOps(t *testing.T, ops []string, steps ...collectionStep) *Netease {
	t.Helper()
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		idx := int(count.Add(1)) - 1
		if idx >= len(steps) || r.URL.Path != steps[idx].path {
			t.Errorf("unexpected request %d: %s", idx, r.URL.Path)
			w.WriteHeader(400)
			return
		}
		c, err := r.Cookie("MUSIC_U")
		if r.Method != "POST" || r.URL.RawQuery != "" || err != nil || c.Value != "test" {
			t.Error("incorrect method, URL or account")
		}
		switch r.URL.Path {
		case "/api/song/like/check":
			if r.FormValue("trackIds") != "[42]" {
				t.Error("expected one track ID")
			}
		case "/api/playlist/manipulate/tracks":
			want := "add"
			if len(ops) > 0 {
				want, ops = ops[0], ops[1:]
			}
			if r.FormValue("trackIds") != "[42]" || r.FormValue("pid") != "100" || r.FormValue("op") != want || r.FormValue("csrf_token") != "testonly" {
				t.Error("incorrect playlist request")
			}
		case "/api/v6/playlist/detail":
			if r.FormValue("id") != "100" || r.FormValue("n") != "1" {
				t.Error("expected ID lookup without fetching all song details")
			}
		}
		fmt.Fprint(w, steps[idx].body)
	}))
	t.Cleanup(func() {
		server.Close()
		if got := int(count.Load()); got != len(steps) {
			t.Errorf("got %d requests, want %d", got, len(steps))
		}
	})
	return &Netease{Base: server.URL, Client: server.Client(), ses: neteaseSession{Cookie: "MUSIC_U=test; __csrf=testonly"}}
}

var heartAccount = collectionStep{"/api/nuser/account/get", `{"code":200,"profile":{"userId":17}}`}
var heartLists = collectionStep{"/api/user/playlist", `{"code":200,"playlist":[{"id":99,"specialType":0,"userId":17},{"id":100,"specialType":5,"userId":17}]}`}

func TestHeartRequiresUniqueOwnedList(t *testing.T) {
	for _, rows := range []string{
		`{"id":100,"specialType":0,"userId":17}`,
		`{"id":100,"specialType":5,"userId":18}`,
		`{"id":100,"specialType":5,"userId":17,"subscribed":true}`,
		`{"id":100,"specialType":5,"userId":17},{"id":101,"specialType":5,"userId":17}`,
	} {
		n := collectionServer(t, heartAccount, collectionStep{heartLists.path, `{"code":200,"playlist":[` + rows + `]}`})
		if n.SetSongLiked(t.Context(), "42", false) == nil {
			t.Error("accepted invalid heart playlist")
		}
	}
}

func TestCollectionSongLikeAndUnlike(t *testing.T) {
	n := collectionServerOps(t, []string{"add", "del"},
		collectionStep{"/api/song/like/check", `{"code":200,"data":[]}`},
		heartAccount, heartLists, collectionStep{"/api/playlist/manipulate/tracks", `{"code":200}`},
		collectionStep{"/api/song/like/check", `{"code":200,"data":[42]}`},
		heartAccount, heartLists, collectionStep{"/api/playlist/manipulate/tracks", `{"code":200}`},
		collectionStep{"/api/song/like/check", `{"code":200,"ids":[]}`},
	)
	if liked, err := n.SongLiked(t.Context(), "42"); err != nil || liked {
		t.Fatal(liked, err)
	}
	for _, liked := range []bool{true, false} {
		if err := n.SetSongLiked(t.Context(), "42", liked); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCollectionRejectsUnknownOrStaleHearts(t *testing.T) {
	for _, reply := range []string{
		`{}`, `{"code":200}`, `{"code":200,"data":[99]}`, `{"code":200,"data":[]}`,
		`{"code":200,"data":[null]}`, `{"code":200,"data":"private"}`,
		`{"code":200,"data":[42],"ids":[]}`,
	} {
		n := collectionServer(t, heartAccount, heartLists, collectionStep{"/api/playlist/manipulate/tracks", `{"code":200}`}, collectionStep{"/api/song/like/check", reply})
		if err := n.SetSongLiked(t.Context(), "42", true); !errors.Is(err, errUnconfirmed) {
			t.Errorf("unexpected result for %s: %v", reply, err)
		}
	}
	for _, tc := range []struct {
		reply string
		want  error
	}{
		{`{"code":301}`, ErrNotSigned}, {`{"code":-460}`, ErrLimited}, {`{"code":460}`, ErrLimited},
		{`{"message":"private"}`, errUnconfirmed}, {`invalid`, errUnconfirmed},
	} {
		n := collectionServer(t, heartAccount, heartLists, collectionStep{"/api/playlist/manipulate/tracks", tc.reply})
		if err := n.SetSongLiked(t.Context(), "42", true); !errors.Is(err, tc.want) {
			t.Errorf("unexpected result for %s: %v", tc.reply, err)
		}
	}
}

func TestCollectionAddVerifiesTrackPastPlaybackLimit(t *testing.T) {
	var ids strings.Builder
	for i := range maxPlaylist {
		fmt.Fprintf(&ids, `{"id":%d},`, i+101)
	}
	body := fmt.Sprintf(`{"code":200,"playlist":{"id":100,"trackCount":%d,"trackIds":[%s{"id":42}]}}`, maxPlaylist+1, ids.String())
	for _, code := range []int{200, 502, 512} {
		n := collectionServer(t,
			collectionStep{"/api/playlist/manipulate/tracks", fmt.Sprintf(`{"code":%d}`, code)},
			collectionStep{"/api/v6/playlist/detail", body},
		)
		if err := n.AddToPlaylist(t.Context(), "42", "100"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCollectionCannotConfirmPlaylist(t *testing.T) {
	const path = "/api/v6/playlist/detail"
	const add = "/api/playlist/manipulate/tracks"
	const empty = `{"code":200,"playlist":{"id":100,"trackCount":0,"trackIds":[]}}`
	n := collectionServer(t, collectionStep{path, empty}, collectionStep{add, `{"code":502}`}, collectionStep{path, empty})
	if present, err := n.SongInPlaylist(t.Context(), "42", "100"); present || err != nil {
		t.Fatal(present, err)
	}
	if err := n.AddToPlaylist(t.Context(), "42", "100"); !errors.Is(err, errUnconfirmed) {
		t.Fatal("unconfirmed duplicate accepted", err)
	}
	for _, reply := range []string{
		`{"code":200,"playlist":{"id":200,"trackCount":1,"trackIds":[{"id":42}]}}`,
		`{"code":200,"playlist":{"id":100,"trackCount":10,"trackIds":[{"id":12}]}}`,
		`{"code":200,"playlist":{"id":100,"trackCount":1,"trackIds":[{}]}}`,
		`{"code":200,"playlist":{"id":100,"trackCount":2,"trackIds":[{"id":12},{"id":12}]}}`,
		`{"code":200,"playlist":{"id":100}}`, `{"code":401}`,
	} {
		n := collectionServer(t, collectionStep{path, reply})
		if present, err := n.SongInPlaylist(t.Context(), "42", "100"); present || err == nil {
			t.Errorf("accepted ambiguous state for %s", reply)
		}
	}
	n = collectionServer(t, collectionStep{add, `{"code":512,"message":"private"}`}, collectionStep{path, empty})
	if err := n.AddToPlaylist(t.Context(), "42", "100"); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("accepted or exposed a failed add")
	}
}

func TestCollectionDoesNotConfirmWithNewLogin(t *testing.T) {
	n := &Netease{ses: neteaseSession{Cookie: "MUSIC_U=first"}}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case heartAccount.path:
			fmt.Fprint(w, heartAccount.body)
			return
		case heartLists.path:
			fmt.Fprint(w, heartLists.body)
			return
		}
		if r.URL.Path != "/api/playlist/manipulate/tracks" {
			t.Error("retried or read another account")
		}
		n.mu.Lock()
		n.ses = neteaseSession{Cookie: "MUSIC_U=second"}
		n.mu.Unlock()
		fmt.Fprint(w, `{"code":200}`)
	}))
	defer s.Close()
	n.Base, n.Client = s.URL, s.Client()
	if err := n.SetSongLiked(t.Context(), "42", true); !errors.Is(err, ErrNotSigned) {
		t.Fatal(err)
	}
}

func TestCollectionNoInvalidRequests(t *testing.T) {
	n := collectionServer(t)
	for _, bad := range []string{"-1", "0", "0123", "1,2", "qq:123", "18446744073709551616", "https://example.invalid/"} {
		if n.SetSongLiked(t.Context(), bad, false) == nil || n.AddToPlaylist(t.Context(), "42", bad) == nil || n.AddToPlaylist(t.Context(), bad, "100") == nil {
			t.Errorf("accepted invalid ID %q", bad)
		}
	}
	n.ses.Expired = true
	if err := n.SetSongLiked(t.Context(), "42", true); !errors.Is(err, ErrNotSigned) {
		t.Fatal(err)
	}
	if err := n.AddToPlaylist(t.Context(), "42", "100"); !errors.Is(err, ErrNotSigned) {
		t.Fatal(err)
	}
}

func TestCollectionOnlyOrdinaryOwnedListsAreEditable(t *testing.T) {
	n := collectionServer(t,
		collectionStep{"/api/nuser/account/get", `{"code":200,"profile":{"userId":17}}`},
		collectionStep{"/api/user/playlist", `{"code":200,"playlist":[
			{"id":1,"specialType":5,"userId":17},
			{"id":2,"specialType":0,"userId":17},
			{"id":3,"specialType":0,"creator":{"userId":17}},
			{"id":4,"specialType":0,"userId":17,"subscribed":true},
			{"id":5,"specialType":0,"userId":18},
			{"id":6,"specialType":0,"userId":17,"creator":{"userId":18}},
			{"id":7,"specialType":0},
			{"id":8,"userId":17},
			{"id":9,"specialType":10,"userId":17}
		]}`},
	)
	lists, err := n.MyPlaylists(t.Context())
	if err != nil || len(lists) != 9 || !lists[0].Liked || !lists[0].Mine {
		t.Fatal(lists, err)
	}
	for _, l := range lists {
		if l.Editable != (l.ID == "2" || l.ID == "3") {
			t.Errorf("unexpected permission for playlist %s", l.ID)
		}
	}
}
