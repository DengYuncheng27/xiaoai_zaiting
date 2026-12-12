package home

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/player"
	"zaiting/internal/store"
)

// Exercise an upgrade with two persisted web sessions, a speaker previously
// assigned to a member, and a legacy personal connection that cannot be read.
func TestHouseholdUpgrade(t *testing.T) {
	cfg := Config{Dir: t.TempDir(), Origin: origin}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	login := func(name, setup string) string {
		t.Helper()
		token, e := a.members.signin(keys{Name: name, Password: "test-password", Setup: setup}, "127.0.0.1")
		if e != nil {
			t.Fatal(e)
		}
		return cookieName + "=" + token
	}
	admin := login("owner", a.members.code)
	guest, err := a.members.alter(keys{Name: "guest", Password: "test-password"}, false)
	if err != nil {
		t.Fatal(err)
	}
	member := login("guest", "")
	adminFile := filepath.Join(cfg.Dir, "cloud-"+a.members.adminID()+".json")
	if a.members.music.File != adminFile {
		t.Fatal("missing connection path after setup")
	}
	if err = store.Save(adminFile, object{"cookie": "example=admin-mock", "name": "private-nickname", "linked_ms": 100}); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(cfg.Dir, "cloud-"+guest.ID+".json")
	legacy := []byte("unreadable personal session")
	if err = os.WriteFile(old, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	devices := filepath.Join(cfg.Dir, "speakers.json")
	if err = store.Save(devices, []object{
		{"id": "room1", "name": "Room", "device": "dev1", "hardware": "QH2P", "voice": true, "default": guest.ID},
		{"id": "room2", "name": "Study", "device": "dev2", "hardware": "OH2P", "voice": true},
	}); err != nil {
		t.Fatal(err)
	}

	a, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("example")
		if err != nil || c.Value != "admin-mock" {
			t.Error("expected household connection")
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/v3/discovery/recommend/songs":
			fmt.Fprint(w, `{"code":200,"data":{"dailySongs":[{"id":41,"name":"same song"}]}}`)
		case "/api/nuser/account/get":
			fmt.Fprint(w, `{"profile":{"userId":111}}`)
		case "/api/user/playlist":
			fmt.Fprint(w, `{"playlist":[{"id":15,"name":"shared playlist","creator":{"nickname":"private-nickname"}}]}`)
		case "/api/song/enhance/player/url/v1":
			fmt.Fprint(w, `{"data":[{"url":"https://example.invalid/test.mp3","code":200}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer cloud.Close()
	a.members.music.Base = cloud.URL
	check := func(cookie, path, body string, want int) string {
		t.Helper()
		w := request(t, a, path, body, cookie)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d", path, w.Code, want)
		}
		return w.Body.String()
	}
	for _, cookie := range []string{admin, member} {
		state := check(cookie, "state", "", 200)
		if !strings.Contains(state, `"linked":true`) || strings.Contains(state, `"default"`) || strings.Contains(state, "admin-mock") || strings.Contains(state, "private-nickname") != (cookie == admin) {
			t.Fatalf("wrong connection details for admin=%t", cookie == admin)
		}
		lists := check(cookie, "library?source=lists", "", 200)
		if !strings.Contains(lists, "shared playlist") || strings.Contains(lists, "private-nickname") != (cookie == admin) {
			t.Error("unexpected playlist metadata")
		}
		if !strings.Contains(check(cookie, "library?source=daily", "", 200), "same song") {
			t.Error("missing household daily")
		}
	}
	// Queued items retain the original actor's history even after the switch.
	item := player.Item{Owner: guest.ID, Song: music.Song{ID: "41"}}
	if url, err := a.Resolve(t.Context(), item); err != nil || url != "https://example.invalid/test.mp3" {
		t.Fatal("failed to resolve old queue item")
	}
	check(member, "speaker", `{"id":"room1","voice":false}`, 403)
	check(admin, "speaker", `{"id":"room1","voice":false,"default":"other"}`, 400)
	check(admin, "speaker", `{"id":"room1"}`, 400)
	if !a.speakers[0].Voice {
		t.Fatal("invalid request turned off voice")
	}
	check(admin, "speaker", `{"id":"room1","voice":false}`, 200)
	data, err := os.ReadFile(devices)
	if err != nil || bytes.Contains(data, []byte(`"default"`)) || a.speakers[0].Voice || !a.speakers[1].Voice {
		t.Fatal("speaker switch changed another room or persisted a binding")
	}
	check(member, "logout", "{}", 200)
	check(member, "library?source=daily", "", 401)
	check(admin, "library?source=daily", "", 200)
	member = login("guest", "")
	check(admin, "logout", "{}", 200)
	check(member, "library?source=daily", "", 200)
	admin = login("owner", "")
	check(admin, "music/unlink", "{}", 200)
	check(admin, "speaker", `{"id":"room1","voice":true}`, 400)
	check(admin, "speaker", `{"id":"room2","voice":false}`, 200)
	if _, err := a.Resolve(t.Context(), item); !errors.Is(err, online.ErrNotSigned) {
		t.Fatal("used personal login after unlink")
	}
	if data, err = os.ReadFile(old); err != nil || !bytes.Equal(data, legacy) {
		t.Fatal("modified legacy session")
	}
	// A usable legacy login must not be selected in the absence of the administrator.
	if err = store.Save(old, object{"cookie": "example=guest-mock"}); err != nil {
		t.Fatal(err)
	}
	a, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if a.members.music.Linked() {
		t.Fatal("restored personal login instead of the household login")
	}
	check(member, "library?source=daily", "", 400)
}
