package home

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMusicAdministrationAndQQOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/qr/key":
			fmt.Fprint(w, `{"data":{"unikey":"mock"}}`)
		case "/login/qr/create":
			fmt.Fprint(w, `{"data":{"qrimg":"data:image/png;base64,iVBORw0KGgo="}}`)
		case "/login/qr/check":
			fmt.Fprint(w, `{"code":803,"cookie":"qqmusic_session=secret-ref"}`)
		case "/login/status":
			fmt.Fprint(w, `{"data":{"profile":{"nickname":"hidden-name"}}}`)
		case "/user/vip":
			fmt.Fprint(w, `{}`)
		case "/user/daily-songs":
			fmt.Fprint(w, `{"songs":[{"mid":"0039MnYb0qxYhV","title":"晴天","id":"97773","interval":268}]}`)
		case "/getLyric":
			fmt.Fprint(w, `{"response":{"lyric":"[00:01.00]文本"}}`)
		case "/logout":
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	t.Setenv("ZAITING_QQ_API", srv.URL)
	cfg := Config{Dir: t.TempDir(), Origin: origin}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	login := func(name, setup string) string {
		id, err := a.members.signin(keys{Name: name, Password: "mock-password", Setup: setup}, "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return cookieName + "=" + id
	}
	owner := login("admin", a.members.code)
	if _, e := a.members.alter(keys{Name: "member", Password: "mock-password"}, false); e != nil {
		t.Fatal(e)
	}
	member := login("member", "")
	ask := func(who, path, body string, code int) string {
		t.Helper()
		w := request(t, a, path, body, who)
		if w.Code != code {
			t.Fatalf("%s: %d want %d", path, w.Code, code)
		}
		if strings.Contains(w.Body.String(), "secret-ref") {
			t.Fatal("exposed login")
		}
		return w.Body.String()
	}
	for _, path := range []string{"start", "check", "cancel", "unlink", "preferred"} {
		ask(member, "music/"+path+"?provider=qq", "{}", 403)
	}
	ask(owner, "music/unknown?provider=invalid", "{}", 400)
	ask(owner, "music/preferred", `{"provider":"qq"}`, 400)
	ask(owner, "music/start?provider=qq", "{}", 200)
	ask(owner, "music/check?provider=qq", "{}", 200)
	ask(owner, "music/preferred", `{"provider":"qq"}`, 200)
	if !strings.Contains(ask(owner, "state", "", 200), "hidden-name") || strings.Contains(ask(member, "state", "", 200), "hidden-name") {
		t.Fatal("account display")
	}
	a, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if a.services.Default() != "qq" || a.services.Preferred() != "qq" {
		t.Fatal("preference or login not saved")
	}
	if !strings.Contains(ask(member, "library?source=daily", "", 200), "qq:0039MnYb0qxYhV") {
		t.Fatal("missing provider prefix")
	}
	if !strings.Contains(ask(member, "lyrics?id=qq%3A0039MnYb0qxYhV", "", 200), "文本") {
		t.Fatal("missing lyrics")
	}
	ask(member, "library?source=daily&provider=netease", "", 400)
	ask(member, "library?source=daily&provider=other", "", 400)
	ask(owner, "music/unlink?provider=unknown", "{}", 400)
	if a.services.Default() != "qq" {
		t.Fatal("wrong connection removed")
	}
	ask(owner, "music/unlink?provider=qq", "{}", 200)
	if a.services.Default() != "" {
		t.Fatal("still linked")
	}
}
