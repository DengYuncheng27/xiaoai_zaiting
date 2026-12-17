package home

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"zaiting/internal/media"
	"zaiting/internal/music"
	"zaiting/internal/player"
	"zaiting/internal/store"
)

func TestVoiceDiagnosticsSharedWithoutAccountAccess(t *testing.T) {
	a, err := New(Config{Origin: origin, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	token, err := a.members.signin(keys{Name: "Owner", Password: "test-password", Setup: a.members.code}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	admin := cookieName + "=" + token
	for path, body := range map[string]string{"guest-access": `{"enabled":true}`, "members": `{"name":"Member","password":"test-password"}`} {
		if r := request(t, a, path, body, admin); r.Code != 200 {
			t.Fatal(r.Body)
		}
	}
	member, err := a.members.signin(keys{Name: "Member", Password: "test-password"}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	d := speaker{ID: "living", Voice: true}
	room, err := player.Open(a.lib, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	a.speakers = []speaker{d}
	a.players[d.ID] = room
	command, err := player.InterpretVoice("播放七里香")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.voiceAction(t.Context(), d, room, a.members.adminID(), heard{action: command, stamp: time.Now().UnixMilli()}); err == nil {
		t.Fatal("missing account")
	}
	for _, cookie := range []string{"", cookieName + "=" + member, admin} {
		s := request(t, a, "state", "", cookie).Body.String()
		r := request(t, a, "diagnostics?room=living", "", cookie)
		body := r.Body.String()
		if !strings.Contains(s, `"heard":"播放七里香"`) || strings.Contains(s, `"steps"`) || r.Code != 200 || !strings.Contains(body, "连接一个音乐平台") || !strings.Contains(body, "播放七里香") || strings.Contains(body, a.members.adminID()) {
			t.Fatal("missing shared failure or exposed account", r.Code, body)
		}
	}
	request(t, a, "guest-access", `{"enabled":false}`, admin)
	if r := request(t, a, "diagnostics?room=living", "", ""); r.Code != 401 || strings.Contains(request(t, a, "state", "", "").Body.String(), "七里香") {
		t.Fatal("guest access was not revoked")
	}
}

func TestGuestAccess(t *testing.T) {
	cfg := Config{Origin: origin, Dir: t.TempDir()}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	check := func(c, path, body string, want int) string {
		t.Helper()
		w := request(t, a, path, body, c)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d: %s", path, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	const on, off = `{"enabled":true}`, `{"enabled":false}`
	check("", "guest-access", on, 401)
	token, err := a.members.signin(keys{Name: "Owner", Password: "test-password", Setup: a.members.code}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	admin := cookieName + "=" + token
	if body := check(admin, "state", "", 200); !strings.Contains(body, `"guestAccess":false`) {
		t.Fatal("access should start disabled")
	}
	for _, bad := range []string{`{}`, `{"enabled":null}`, `{"enabled":1}`, `{"enabled":true,"admin":true}`} {
		check(admin, "guest-access", bad, 400)
	}
	check("", "library?source=daily", "", 401)
	check(admin, "guest-access", on, 200)
	check(admin, "members", `{"name":"Named user","password":"test-password"}`, 200)
	user, err := a.members.signin(keys{Name: "Named user", Password: "test-password"}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	memberCookie := cookieName + "=" + user
	check(memberCookie, "guest-access", off, 403)
	if body := check(memberCookie, "state", "", 200); !strings.Contains(body, "Named user") || strings.Contains(body, `"guest"`) {
		t.Fatal("named login lost")
	}
	check(memberCookie, "logout", "{}", 200)
	if err = store.Save(a.members.music.File, object{"cookie": "example=mock", "name": "private-music"}); err != nil {
		t.Fatal(err)
	}
	cfg.PairOnly = true
	a, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	check("", "library?source=daily", "", 401)
	check(admin, "guest-access", on, 403)
	cfg.PairOnly = false
	a, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.lib = music.Demo{}
	room, err := player.Open(a.lib, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	a.speakers = []speaker{{ID: "test", Name: "Test room"}}
	a.players["test"] = room
	check(admin, "action", `{"room":"test","kind":"start","source":"daily"}`, 200)
	for _, body := range []string{check("", "state", "", 200), check(memberCookie, "state", "", 200), check("", "queue?room=test", "", 200)} {
		for _, hidden := range []string{a.members.adminID(), "Owner", "private-music", "Named user", `"members"`, `"guestAccess"`, `"admin":true`} {
			if strings.Contains(body, hidden) {
				t.Fatal("guest visible private field", hidden)
			}
		}
	}
	if body := check("", "state", "", 200); !strings.Contains(body, `"guest":true`) || len(a.members.Sessions) != 1 || len(a.members.People) != 2 {
		t.Fatal("guest should be transient")
	}
	for _, route := range []string{"guest-access", "members", "speaker", "mi/sync", "mi/start", "mi/unlink", "music/start", "music/unlink", "logout"} {
		check("", route, off, 403)
	}
	check("", "mi/image", "", 403)
	check("", "library?source=daily", "", 200)
	check("", "action", `{"room":"test","kind":"pause"}`, 200)
	check("", "action", `{"room":"test","kind":"start","source":"liked"}`, 200)
	if len(room.Recent(guestID)) != 1 || len(room.Recent(a.members.adminID())) != 1 {
		t.Fatal("guest and admin play history must be separate")
	}

	// Simulate local audio without contacting an upstream service.
	browser := func() *http.Cookie {
		t.Helper()
		w := request(t, a, "local/interpret", `{"phrase":"随便放点音乐"}`, "")
		cookies := w.Result().Cookies()
		if w.Code != 200 || len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Name == cookieName {
			t.Fatal("missing isolated browser identity")
		}
		return cookies[0]
	}
	first, second := browser(), browser()
	path := strings.TrimPrefix(a.browsers.Add(guestID, digest(first.Value), "tab", &media.Clip{}), "/api/")
	defer a.browsers.RevokeAll()
	check(first.String(), path, "", 200)
	check(second.String(), path, "", 404)
	check(admin, path, "", 404)
	check(admin, "guest-access", off, 200)
	check(first.String(), path, "", 401)
	check("", "action", `{"room":"test","kind":"pause"}`, 401)
	check(admin, "guest-access", on, 200)
	check(first.String(), path, "", 404)
	check(admin, "guest-access", off, 200)
	a, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(check("", "state", "", 200), `"user"`) {
		t.Fatal("guest access survived disabling")
	}
	check(admin, "members", `{"name":"Another user","password":"test-password"}`, 200)
}
