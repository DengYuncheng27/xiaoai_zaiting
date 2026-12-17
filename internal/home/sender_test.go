package home

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"zaiting/internal/store"
)

func TestFirstSenderRequiresOneBoundSpeakerAndOwnsOnlyItsConfig(t *testing.T) {
	dir := t.TempDir()
	token := strings.Repeat("p", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/devices" {
			t.Error("unexpected speaker action")
		}
		fmt.Fprint(w, `{"devices":["a","a","other","b"]}`)
	}))
	defer srv.Close()
	set := func(ds ...speaker) {
		t.Helper()
		if err := store.Save(filepath.Join(dir, "speakers.json"), ds); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := CheckBoundSender(dir); err == nil {
		t.Fatal("unexpected sender")
	}
	set(speaker{ID: "absent"})
	if err := InstallSender(dir, srv.URL, strings.NewReader(token)); err == nil {
		t.Fatal("duplicate or unbound receivers were counted")
	}
	if b, err := LoadSender(dir); b != nil || err != nil {
		t.Fatal("failed install wrote settings")
	}
	set(speaker{ID: "a"}, speaker{ID: "a"}, speaker{ID: "absent"})
	if err := InstallSender(dir, srv.URL, strings.NewReader(token+"\n")); err != nil {
		t.Fatal(err)
	}
	if n, err := CheckBoundSender(dir); err != nil || n != 1 {
		t.Fatal("single speaker install", n, err)
	}
	set(speaker{ID: "a"}, speaker{ID: "b"})
	if n, err := CheckBoundSender(dir); err != nil || n != 2 {
		t.Fatal("bad bound count", n, err)
	}
	if err := InstallSender(dir, srv.URL, strings.NewReader(token+"x")); err == nil {
		t.Fatal("existing settings replaced")
	}
	if err := InstallSender(dir, "off", strings.NewReader(token+"x")); err == nil {
		t.Fatal("wrong key could undo installation")
	}
	if err := InstallSender(dir, "off", strings.NewReader(token)); err != nil {
		t.Fatal(err)
	}
	if b, err := LoadSender(dir); b != nil || err != nil {
		t.Fatal("rollback did not remove settings")
	}
}

func TestMiPlayConfig(t *testing.T) {
	dir := t.TempDir()
	if b, err := LoadSender(dir); b != nil || err != nil {
		t.Fatal("unexpected sender")
	}
	token := strings.Repeat("p", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/devices" || r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"devices":["a","b"]}`)
	}))
	defer srv.Close()
	if n, err := CheckSender(srv.URL, strings.NewReader(token)); err != nil || n != 2 {
		t.Fatal("read-only discovery", n, err)
	}
	if b, err := LoadSender(dir); b != nil || err != nil {
		t.Fatal("discovery unexpectedly enabled the sender")
	}
	if e := ConfigureSender(dir, srv.URL, strings.NewReader(token+"\n")); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{"", strings.Repeat("p", 64) + "x", strings.Repeat("p", 1025)} {
		if e := ConfigureSender(dir, srv.URL, strings.NewReader(bad)); e == nil {
			t.Error("invalid secret saved")
		}
	}
	b, e := LoadSender(dir)
	if e != nil || b == nil {
		t.Fatal("lost good configuration", e)
	}
	if _, e = b.Devices(t.Context()); e != nil {
		t.Error(e)
	}
	for range 2 {
		if e = ConfigureSender(dir, "off", nil); e != nil {
			t.Error(e)
		}
		if b, e = LoadSender(dir); b != nil || e != nil {
			t.Error("sender still enabled")
		}
	}
}
