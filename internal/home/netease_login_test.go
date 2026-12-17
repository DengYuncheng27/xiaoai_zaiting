package home

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zaiting/internal/online"
)

func TestQRBindingPerBrowserAndIdentity(t *testing.T) {
	a := &App{verifyHost: "127.0.0.1:18564"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login/qrcode/unikey":
			io.WriteString(w, `{"code":200,"unikey":"local"}`)
		case "/api/login/qrcode/client/login":
			if r.FormValue("secureCaptcha") == "" {
				io.WriteString(w, `{"code":8821}`)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "updated"})
			io.WriteString(w, `{"code":803}`)
		case "/api/nuser/account/get":
			io.WriteString(w, `{"code":200,"profile":{"nickname":"test"}}`)
		}
	}))
	defer server.Close()
	n := &online.Netease{Client: server.Client(), Base: server.URL}
	const id = "0123456789abcdef0123456789abcdef"
	req := func(profile, proof string, cookie *http.Cookie) *http.Request {
		r := httptest.NewRequest("POST", "/api/music/check", strings.NewReader(fmt.Sprintf(`{"id":"%s","proof":"%s"}`, id, proof)))
		r.Header.Set(identityHeader, profile)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		return r
	}
	w := httptest.NewRecorder()
	if _, _, err := a.startNetease(w, req("profileA", "", nil), n); err != nil {
		t.Fatal(err)
	}
	cookies := w.Result().Cookies()
	if w.Header().Get("Content-Type") != "image/png" || len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Path != "/api/music/" {
		t.Fatal("expected private one-scan cookie")
	}
	c := cookies[0]
	if _, err := a.checkNetease(req("profileA", "", nil), n); err == nil {
		t.Fatal("missing browser accepted")
	}
	state, err := a.checkNetease(req("profileA", "", c), n)
	if err != nil || state != online.QRVerify || a.musicLoginStatus(state)["verification"] != "http://"+a.verifyHost {
		t.Fatal(state, err)
	}
	if _, err := a.checkNetease(req("profileB", "proof", c), n); err == nil {
		t.Fatal("another profile confirmed pending scan")
	}
	if _, err := a.checkNetease(req("profileA", "proof", c), &online.Netease{}); err == nil {
		t.Fatal("another client confirmed pending scan")
	}
	other := *c
	other.Value = "different"
	if _, err := a.checkNetease(req("profileA", "proof", &other), n); err == nil {
		t.Fatal("another browser confirmed pending scan")
	}
	if _, _, err := a.cancelNetease(req("profileA", "", &other), n); err != nil {
		t.Fatal(err)
	}
	if state, err := a.checkNetease(req("profileA", "proof", c), n); state != online.QRDone || err != nil || !n.Linked() {
		t.Fatal(state, err)
	}
}

func TestIsolatedNeteaseVerificationPage(t *testing.T) {
	a := &App{cfg: Config{Origin: "http://127.0.0.1:29999"}, host: "127.0.0.1:29999"}
	if err := a.StartVerification(t.Context(), "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	verify := "http://" + a.verifyHost
	if verify == a.cfg.Origin {
		t.Fatal("shared verification origin")
	}
	for path, code := range map[string]int{"/api/state": 404, "/music-verification": 200, "/music-verification?test": 403} {
		res, err := http.Get(verify + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != code {
			t.Fatal(path, res.StatusCode, err)
		}
		if code == 200 {
			csp := res.Header.Get("Content-Security-Policy")
			if !strings.Contains(csp, "frame-ancestors "+a.cfg.Origin+";") || !strings.Contains(csp, "sandbox allow-scripts allow-same-origin") || !strings.Contains(string(body), a.cfg.Origin) || strings.Contains(string(body), "__NONCE__") {
				t.Error("missing origin restrictions")
			}
		}
	}
	r := httptest.NewRequest("GET", a.cfg.Origin+"/", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	w := httptest.NewRecorder()
	a.Handler(http.NotFoundHandler()).ServeHTTP(w, r)
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "frame-src 'self' "+verify) || strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "dun.163.com") {
		t.Fatal("third-party SDK exposed to player")
	}
}
