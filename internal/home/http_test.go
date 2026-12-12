package home

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const origin = "http://192.168.1.10:18562"

func request(t *testing.T, a *App, path, body, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r := httptest.NewRequest(method, origin+"/api/"+path, strings.NewReader(body))
	r.Header.Set("X-Zaiting", "1")
	r.Header.Set("Origin", origin)
	r.RemoteAddr = "192.168.1.20:2233"
	if cookie != "" {
		r.Header.Set("Cookie", cookie)
	}
	w := httptest.NewRecorder()
	a.Handler(http.NotFoundHandler()).ServeHTTP(w, r)
	return w
}
func TestFirstRun(t *testing.T) {
	cfg := Config{Dir: t.TempDir(), Origin: origin, PairOnly: true}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	code, err := os.ReadFile(filepath.Join(cfg.Dir, "setup.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if w := request(t, a, "session", `{"name":"test","password":"12345678"}`, ""); w.Code != 400 {
		t.Fatal(w.Code)
	}
	b, _ := json.Marshal(keys{Name: "test", Password: "12345678", Setup: string(code)})
	w := request(t, a, "session", string(b), "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"admin":true`)) {
		t.Fatal(w.Body)
	}
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatal("insecure cookie")
	}
	cookie := c.String()
	if _, err = os.Stat(filepath.Join(cfg.Dir, "setup.txt")); !os.IsNotExist(err) {
		t.Fatal("setup code not removed")
	}
	if w = request(t, a, "members", `{"name":"2","password":"12345678"}`, cookie); w.Code != 200 {
		t.Fatal(w.Body)
	}
	a, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if w = request(t, a, "state", "", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"2"`) {
		t.Fatal(w.Body)
	}
	if w = request(t, a, "action", `{"room":"x","kind":"next"}`, cookie); w.Code != 403 {
		t.Fatal("pair-only must reject playback")
	}
	if w = request(t, a, "local/prepare", `{"id":"1","tab":"browser-1234"}`, cookie); w.Code != 403 {
		t.Fatal("pair-only must reject local playback")
	}
	if w = request(t, a, "logout", "{}", cookie); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w = request(t, a, "library?source=lists", "", cookie); w.Code != 401 {
		t.Fatal("stale session")
	}
	if w = request(t, a, "session", `{"name":"2","password":"12345678"}`, ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	second := w.Result().Cookies()[0].String()
	if w = request(t, a, "mi/start", "{}", second); w.Code != 403 {
		t.Fatal("non-admin access")
	}
	for _, op := range []string{"start", "check", "cancel", "unlink"} {
		if w := request(t, a, "music/"+op, "{}", second); w.Code != http.StatusForbidden {
			t.Errorf("member could manage household login via %s: %d", op, w.Code)
		}
	}
	if w := request(t, a, "logout", "{}", second); w.Code != http.StatusOK {
		t.Fatal("member cannot end their own session")
	}
}
func TestNetworkBoundary(t *testing.T) {
	a, _ := New(Config{Demo: true, Origin: origin})
	for _, m := range []struct{ ip, host, from string }{
		{"203.0.113.4:4567", "192.168.1.10:18562", origin},
		{"192.168.1.2:22", "unknown.example", origin},
		{"192.168.1.2:22", "192.168.1.10:18562", "http://unknown.example"},
	} {
		r := httptest.NewRequest("POST", origin+"/api/action", nil)
		r.RemoteAddr = m.ip
		r.Host = m.host
		r.Header.Set("Origin", m.from)
		r.Header.Set("X-Zaiting", "1")
		w := httptest.NewRecorder()
		a.Handler(http.NotFoundHandler()).ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
}
