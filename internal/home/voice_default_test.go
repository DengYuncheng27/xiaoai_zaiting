package home

import (
	"fmt"
	"testing"
	"zaiting/internal/xiaomi"
)

func TestNewXiaoaiDefaultsOnAndRemembersOptOut(t *testing.T) {
	cfg := Config{Dir: t.TempDir(), Origin: origin}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	token, err := a.members.signin(keys{Name: "owner", Password: "test-password", Setup: a.members.code}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	first := xiaomi.Device{Hardware: "OH1P", DeviceID: "one"}
	second := xiaomi.Device{Hardware: "OH2P", DeviceID: "two"}
	sync := func(devices ...xiaomi.Device) {
		t.Helper()
		if err := a.discover(t.Context(), devices); err != nil {
			t.Fatal(err)
		}
	}
	sync(first)
	if !a.speakers[0].Voice {
		t.Fatal("initial voice disabled")
	}
	body := fmt.Sprintf(`{"id":"%s","voice":false}`, a.speakers[0].ID)
	if w := request(t, a, "speaker", body, cookieName+"="+token); w.Code != 200 {
		t.Fatal(w.Code)
	}
	first.Alias = "renamed"
	sync(second, first)
	if !a.speakers[0].Voice || a.speakers[1].Voice {
		t.Fatal("sync overwrote preference")
	}
	sync(second)
	a, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sync(first, second)
	if a.speakers[0].Voice || !a.speakers[1].Voice {
		t.Fatal("lost choice after partial list and restart")
	}
}
