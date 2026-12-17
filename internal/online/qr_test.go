package online

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestQRStatusAndConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		code   int
		status string
	}{
		{"waiting", 801, QRWaiting}, {"scanned", 802, QRScanned}, {"expired", 800, QRExpired},
		{"challenge", 8821, QRVerify}, {"appCheck", 8830, ""}, {"other", 8999, ""},
		{"noCookie", 803, ""}, {"revoked", 803, ""}, {"noProfile", 803, ""},
		{"ok", 803, QRDone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/login/qrcode/unikey":
					if r.Header.Get("Cookie") != "" || r.FormValue("type") != "1" {
						t.Error("unexpected QR start context")
					}
					http.SetCookie(w, &http.Cookie{Name: "flow", Path: "/", Value: "first"})
					io.WriteString(w, `{"code":200,"unikey":"example"}`)
				case "/api/login/qrcode/client/login":
					if r.FormValue("type") != "1" || r.FormValue("key") != "example" || r.Header.Get("Cookie") != "flow=first" {
						t.Error("lost QR session")
					}
					if tc.name != "noCookie" {
						http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "initial"})
						http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "current"})
						http.SetCookie(w, &http.Cookie{Name: "__csrf", Value: "test"})
					}
					if tc.name == "revoked" {
						http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "gone", MaxAge: -1})
					}
					fmt.Fprintf(w, `{"code":%d,"message":"sensitive-upstream-message"}`, tc.code)
				case "/api/nuser/account/get":
					if r.Header.Get("Cookie") != "MUSIC_U=current; __csrf=test" {
						t.Error("incorrect final account cookies")
					}
					if tc.name == "noProfile" {
						io.WriteString(w, `{"code":200}`)
						return
					}
					io.WriteString(w, `{"code":200,"profile":{"userId":5,"vipType":1}}`)
				default:
					t.Error("unexpected network request")
				}
			}))
			defer api.Close()
			n := &Netease{Client: api.Client(), Base: api.URL}
			if _, err := n.StartQR(t.Context()); err != nil {
				t.Fatal("start")
			}
			res, err := n.QR(t.Context())
			if (err != nil) != (tc.status == "") || res != tc.status || n.Linked() != (tc.status == QRDone) {
				t.Fatalf("unexpected status %s", res)
			}
			if tc.status == QRDone && !n.Account().VIP {
				t.Error("profile not checked")
			}
			n.CancelQR()
			if _, err = n.QR(t.Context()); !errors.Is(err, ErrNoQR) {
				t.Error("cancel did not clear attempt")
			}
		})
	}
}

func TestOldPollCannotSignInReplacement(t *testing.T) {
	pending := make(chan struct{})
	resume := make(chan struct{})
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login/qrcode/unikey":
			io.WriteString(w, `{"code":200,"unikey":"same"}`)
		case "/api/login/qrcode/client/login":
			http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "sensitive-old"})
			io.WriteString(w, `{"code":803}`)
		case "/api/nuser/account/get":
			close(pending)
			<-resume
			io.WriteString(w, `{"code":200,"profile":{"userId":1}}`)
		}
	}))
	defer api.Close()
	n := &Netease{Client: api.Client(), Base: api.URL}
	if _, err := n.StartQR(t.Context()); err != nil {
		t.Fatal("start")
	}
	finished := make(chan error, 1)
	go func() { _, err := n.QR(t.Context()); finished <- err }()
	select {
	case <-pending:
	case <-finished:
		t.Fatal("login stopped before account check")
	}
	n.CancelQR()
	_, err := n.StartQR(t.Context())
	close(resume)
	if err != nil || !errors.Is(<-finished, ErrNoQR) || n.Linked() {
		t.Fatal("old login survived replacement")
	}
}

func TestOnlyPendingQRCanCompleteChallenge(t *testing.T) {
	const proof = "abc:.=/+%&-123"
	var checks, profiles int
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login/qrcode/unikey":
			io.WriteString(w, `{"code":200,"unikey":"test"}`)
		case "/api/login/qrcode/client/login":
			checks++
			if checks == 1 {
				io.WriteString(w, `{"code":8821}`)
				return
			}
			if r.FormValue("secureCaptcha") != proof || checks != 2 {
				t.Error("proof not passed as one opaque value")
			}
			http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "updated"})
			io.WriteString(w, `{"code":803}`)
		case "/api/nuser/account/get":
			profiles++
			if profiles == 1 {
				w.WriteHeader(503)
				return
			}
			io.WriteString(w, `{"code":200,"profile":{"nickname":"test","vipType":1}}`)
		}
	}))
	defer api.Close()
	n := &Netease{Client: api.Client(), Base: api.URL, ses: neteaseSession{Cookie: "previous", LinkedMS: 101}}
	if _, err := n.StartAttempt(t.Context(), "second"); err != nil {
		t.Fatal(err)
	}
	if _, err := n.PollAttempt(t.Context(), "second", proof); err == nil {
		t.Fatal("accepted unsolicited proof")
	}
	for range 2 {
		if state, err := n.PollAttempt(t.Context(), "second", ""); err != nil || state != QRVerify {
			t.Fatal(state, err)
		}
	}
	n.CancelAttempt("first")
	if _, err := n.PollAttempt(t.Context(), "first", proof); err == nil {
		t.Fatal("accepted stale proof")
	}
	if n.cookie() != "previous" || n.Account().LinkedMS != 101 {
		t.Fatal("replaced before confirmation")
	}
	if state, err := n.PollAttempt(t.Context(), "second", proof); err != nil || state != QRDone {
		t.Fatal(state, err)
	}
	if _, err := n.PollAttempt(t.Context(), "second", proof); err == nil {
		t.Fatal("accepted repeated proof")
	}
	if n.cookie() != "MUSIC_U=updated" || checks != 2 || profiles != 2 || n.Account().LinkedMS <= 101 {
		t.Fatal("failed to confirm replacement")
	}
}

func TestQRExpiryAndUnverifiedReplacement(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login/qrcode/unikey":
			io.WriteString(w, `{"code":200,"unikey":"test"}`)
		case "/api/login/qrcode/client/login":
			http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "unchecked"})
			io.WriteString(w, `{"code":803}`)
		case "/api/nuser/account/get":
			io.WriteString(w, `{"code":301}`)
		}
	}))
	defer api.Close()
	n := &Netease{Base: api.URL, Client: api.Client(), ses: neteaseSession{Cookie: "previous"}}
	if _, err := n.StartQR(t.Context()); err != nil {
		t.Fatal(err)
	}
	n.login.until = time.Now().Add(-time.Second)
	if state, err := n.QR(t.Context()); err != nil || state != QRExpired {
		t.Fatal(state, err)
	}
	if _, err := n.StartQR(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := n.QR(t.Context()); err == nil || n.cookie() != "previous" {
		t.Fatal("unverified session changed existing credentials")
	}
}
