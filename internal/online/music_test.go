package online

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestDailyAccountAndTrackPermissions(t *testing.T) {
	const session = "dummy_session"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Error("expected POST")
		}
		if c, _ := r.Cookie("MUSIC_U"); c == nil || c.Value != session {
			t.Error("wrong account")
		}
		switch r.URL.Path {
		case "/api/v3/discovery/recommend/songs":
			fmt.Fprint(w, `{"code":200,"data":{"dailySongs":[{"id":101,"dt":250000,"name":"A","ar":[{"name":"B"}],"al":{"name":"C","picUrl":"http://p1.music.126.net/test.jpg"}}]}}`)
		case neteaseURL:
			if r.FormValue("encodeType") != "mp3" {
				t.Error("expected mp3")
			}
			switch r.FormValue("ids") {
			case "[101]":
				fmt.Fprint(w, `{"data":[{"url":"https://m4.music.126.net/101.mp3","code":200,"type":"mp3","freeTrialInfo":null}]}`)
			case "[102]":
				fmt.Fprint(w, `{"data":[{"url":"https://m4.music.126.net/102.mp3","code":200,"type":"mp3","freeTrialInfo":{"start":0}}]}`)
			case "[103]":
				fmt.Fprint(w, `{"data":[{"code":403}]}`)
			}
		default:
			t.Error("unexpected request", r.URL.Path)
		}
	}))
	defer server.Close()
	n := &Netease{Base: server.URL, Client: server.Client()}
	if _, err := n.Daily(t.Context()); err != ErrNotSigned {
		t.Fatal(err)
	}
	n.ses.Cookie = "MUSIC_U=" + session
	songs, e := n.Daily(t.Context())
	if e != nil || len(songs) != 1 || songs[0].Artist != "B" || songs[0].DurationMS != 250000 || songs[0].Cover != "https://p1.music.126.net/test.jpg?param=500y500" {
		t.Fatal(songs, e)
	}
	if _, e = n.Resolve(t.Context(), songs[0]); e != nil {
		t.Fatal(e)
	}
	for id, want := range map[string]error{"102": ErrTrial, "103": ErrRestricted} {
		if u, e := n.Resolve(t.Context(), SongForTest(id)); u != "" || !errors.Is(e, want) {
			t.Fatal(id, e)
		}
	}
}
func SongForTest(id string) Saved { return Saved{ID: id} }
func TestQRAndLocalUnlink(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login/qrcode/unikey":
			fmt.Fprint(w, `{"unikey":"sample"}`)
		case "/api/login/qrcode/client/login":
			http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "testonly"})
			fmt.Fprint(w, `{"code":803}`)
		case "/api/nuser/account/get":
			fmt.Fprint(w, `{"code":200,"profile":{"nickname":"user","vipType":11}}`)
		default:
			t.Error("should not call global logout")
		}
	}))
	defer server.Close()
	file := filepath.Join(t.TempDir(), "member.json")
	n := &Netease{Base: server.URL, Client: server.Client(), File: file}
	if _, err := n.StartQR(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, err := n.QR(t.Context()); err != nil || got != QRDone {
		t.Fatal(got, err)
	}
	saved := &Netease{File: file}
	if err := saved.Load(); err != nil || !saved.Account().VIP {
		t.Fatal(err)
	}
	if err := n.Logout(context.Background()); err != nil || n.Linked() {
		t.Fatal(err)
	}
	after := &Netease{File: file}
	if e := after.Load(); e != nil || after.Linked() {
		t.Fatal(e)
	}
}
