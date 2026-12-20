package home

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"zaiting/internal/media"
	"zaiting/internal/player"
	"zaiting/internal/store"
)

func identityRequest(t *testing.T, a *App, id, cookie, path, body string, code int) string {
	t.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r := httptest.NewRequest(method, origin+"/api/"+path, strings.NewReader(body))
	r.Header.Set("X-Zaiting", "1")
	r.Header.Set(identityHeader, id)
	r.Header.Set("Cookie", cookie)
	r.Header.Set("Origin", origin)
	r.RemoteAddr = "192.168.1.20:2444"
	w := httptest.NewRecorder()
	a.Handler(http.NotFoundHandler()).ServeHTTP(w, r)
	if w.Code != code {
		t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, code, w.Body)
	}
	return w.Body.String()
}

// Exercise the real API with two independently persisted music sessions.
// Both sessions have identical timestamps to detect platform-only caches.
func TestMusicProfiles(t *testing.T) {
	cfg := Config{Dir: t.TempDir(), Origin: origin}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	token, err := a.members.signin(keys{Name: "admin-hidden", Password: "test-password", Setup: a.members.code}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	admin := cookieName + "=" + token
	call := func(id, path, body string, status int) string {
		t.Helper()
		return identityRequest(t, a, id, "", path, body, status)
	}
	call(homeID, "profiles", `{"name":"A"}`, 401)
	identityRequest(t, a, homeID, admin, "guest-access", `{"enabled":true}`, 200)
	create := func(name string) string {
		t.Helper()
		body := call(homeID, "profiles", fmt.Sprintf(`{"name":"%s","avatar":3}`, name), 200)
		var p listener
		if json.Unmarshal([]byte(body), &p) != nil || !personalID.MatchString(p.ID) || p.Name != name || p.Avatar != 3 {
			t.Fatal(body)
		}
		return p.ID
	}
	x, y := create("A"), create("B")
	call(homeID, "profiles", `{"name":" a "}`, 409)
	call(homeID, "profiles", `{"name":" ","avatar":2}`, 400)
	call(homeID, "profiles", `{"name":"C","avatar":16}`, 400)
	call(homeID, "profiles", `{"name":"C","admin":true}`, 400)
	call(homeID, "profile", `{"name":"C"}`, 403)
	call(y, "profile", `{"name":"室友","avatar":9}`, 200)
	call(x, "mi/unlink", "{}", 403)
	call(x, "members", "{}", 403)
	call(x, "guest-access", `{"enabled":false}`, 403)
	call(x, "music/preferred", `{"provider":"netease"}`, 403)
	call(y, "music/unlink?provider=qq", "{}", 400)
	call(a.members.adminID(), "music/unlink", "{}", 404)
	call("p-zzzzzzzzzzzzzzzz", "library?source=daily", "", 404)
	call(y, "voice-profile", fmt.Sprintf(`{"id":"%s"}`, x), 403)
	call(x, "library?source=daily", "", 400)
	if err := store.Save(a.members.music.File, object{"cookie": "example=home", "linked_ms": 900, "name": "original"}); err != nil {
		t.Fatal(err)
	}
	for id, label := range map[string]string{x: "A", y: "B"} {
		client := a.identities.library(id).cloud
		if err := store.Save(client.File, object{"cookie": "example=" + label, "name": "account-" + label, "vip": true, "linked_ms": 101}); err != nil {
			t.Fatal(err)
		}
	}
	a, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if a.members.music.Account().Name != "original" {
		t.Fatal("lost original binding")
	}
	var mu sync.Mutex
	liked := map[string]bool{}
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("example")
		if err != nil || (c.Value != "A" && c.Value != "B") {
			t.Error("unexpected music identity")
			w.WriteHeader(403)
			return
		}
		label := c.Value
		switch r.URL.Path {
		case "/api/nuser/account/get":
			fmt.Fprint(w, `{"profile":{"userId":123}}`)
		case "/api/user/playlist":
			fmt.Fprintf(w, `{"code":200,"playlist":[{"id":123,"name":"playlist-%s","userId":123},{"id":124,"specialType":5,"userId":123}]}`, label)
		case "/api/v3/discovery/recommend/songs":
			fmt.Fprintf(w, `{"code":200,"data":{"dailySongs":[{"id":41,"name":"daily-%s","dt":240000},{"id":42,"name":"next-%s","dt":240000}]}}`, label, label)
		case "/api/v3/song/detail":
			fmt.Fprintf(w, `{"songs":[{"id":43,"name":"request-%s","dt":200000}]}`, label)
		case "/api/playlist/manipulate/tracks":
			if r.FormValue("pid") != "124" {
				t.Error("wrong heart playlist")
			}
			mu.Lock()
			liked[label] = r.FormValue("op") == "add"
			mu.Unlock()
			fmt.Fprint(w, `{"code":200}`)
		case "/api/song/like/check":
			mu.Lock()
			defer mu.Unlock()
			if liked[label] {
				fmt.Fprint(w, `{"code":200,"data":[41]}`)
			} else {
				fmt.Fprint(w, `{"code":200,"data":[]}`)
			}
		case "/api/song/enhance/player/url/v1":
			fmt.Fprintf(w, `{"data":[{"url":"https://example.invalid/%s.mp3","code":200}]}`, label)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	for _, id := range []string{homeID, x, y} {
		a.identities.library(id).cloud.Base = mock.URL
	}
	for id, label := range map[string]string{x: "A", y: "B"} {
		state := call(id, "state", "", 200)
		if strings.Contains(state, "admin-hidden") || strings.Contains(state, "example=") || strings.Contains(state, "original") || strings.Contains(state, `"admin":true`) || !strings.Contains(state, "account-"+label) || !strings.Contains(state, "室友") {
			t.Fatal("profile data or permissions incorrect")
		}
		if !strings.Contains(call(id, "library?source=daily", "", 200), "daily-"+label) || !strings.Contains(call(id, "library?source=lists&provider=netease", "", 200), "playlist-"+label) {
			t.Fatal("wrong library")
		}
	}
	call(y, "library?source=daily&linked_ms=99", "", 409)
	call(x, "local/mix", `{"linked_ms":99}`, 409)
	call(y, "local/prepare", `{"id":"41","tab":"123456789012","linked_ms":99}`, 422)
	if a.identities.voice() != homeID {
		t.Fatal("voice and browser should share the default music identity")
	}
	identityRequest(t, a, x, admin, "voice-profile", fmt.Sprintf(`{"id":"%s"}`, x), 200)
	room, err := player.Open(a.lib, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	a.players["room"] = room
	a.speakers = []speaker{{ID: "room", Name: "test"}}
	call(x, "action", `{"room":"room","kind":"start","source":"daily"}`, 200)
	before := room.Status()
	call(y, "action", `{"room":"room","kind":"start","source":"daily","linked_ms":99}`, 409)
	call(y, "action", `{"room":"room","kind":"enqueue","query":"43","linked_ms":99}`, 409)
	state := call(y, "state", "", 200)
	if !strings.Contains(state, `"owner":"`+x+`"`) || !before.Playing || room.Status().Revision != before.Revision || a.identities.voice() != x {
		t.Fatal("switch changed speaker or voice owner")
	}
	call(y, "song-save", `{"song":"41","liked":true,"linked_ms":101}`, 200)
	for id, want := range map[string]string{x: "false", y: "true"} {
		if !strings.Contains(call(id, "song-save?song=41&linked_ms=101", "", 200), `"liked":`+want) {
			t.Fatal("heart crossed profiles")
		}
	}
	call(y, "action", `{"room":"room","kind":"enqueue","query":"43"}`, 200)
	if !strings.Contains(call(x, "queue?room=room", "", 200), `"owner":"`+y+`"`) {
		t.Fatal("missing queue attribution")
	}
	for i, id := range []string{x, y, x} {
		if i > 0 {
			call(y, "action", `{"room":"room","kind":"next"}`, 200)
		}
		item := room.Status().Current
		url, err := a.Resolve(t.Context(), item)
		if err != nil || item.Owner != id || item.LinkedMS != 101 || url != "https://example.invalid/"+map[string]string{x: "A", y: "B"}[id]+".mp3" {
			t.Fatalf("bad ownership on item %d: %v", i, err)
		}
	}
	if strings.Contains(call(x, "library?source=recent&room=room", "", 200), "request-B") {
		t.Fatal("history leaked across identities")
	}
	path := a.browsers.AddFrom(guestID, digest("guest-browser"), "tab", streamProvider(x, "netease"), &media.Clip{})
	defer a.browsers.RevokeAll()
	call(y, "music/unlink", "{}", 200)
	call(y, "local/prepare", `{"id":"41","tab":"123456789012","linked_ms":101}`, 422)
	identityRequest(t, a, "", "zt_browser=guest-browser", strings.TrimPrefix(path, "/api/"), "", 200)
	call(y, "library?source=daily", "", 400)
	call(x, "library?source=daily", "", 200)
	if !room.Status().Playing {
		t.Fatal("unrelated unlink interrupted playback")
	}
	// Device diagnostics must check the voice selection even if the
	// original household login is no longer connected.
	identityRequest(t, a, homeID, admin, "music/unlink", "{}", 200)
	turn := heard{action: player.Action{Kind: "start", Source: "daily"}, stamp: time.Now().UnixMilli()}
	if err := a.voiceAction(t.Context(), a.speakers[0], room, a.identities.voice(), turn); err != nil || room.Status().Current.Owner != x || room.Status().Current.Song.Title != "daily-A" {
		t.Fatal("voice did not use its selected identity", err)
	}
	again, err := New(cfg)
	if err != nil || again.identities.voice() != x || again.identities.library(y).cloud.Linked() || !again.identities.library(x).cloud.Linked() {
		t.Fatal("recovery mixed up profiles")
	}
}
