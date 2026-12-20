package home

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

func TestDevicePreferencesAndRemoval(t *testing.T) {
	cfg := Config{Dir: t.TempDir(), Origin: origin}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	login := func(name, setup string) string {
		t.Helper()
		token, err := a.members.signin(keys{Name: name, Password: "test-password", Setup: setup}, "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return cookieName + "=" + token
	}
	admin := login("owner", a.members.code)
	if _, err = a.members.alter(keys{Name: "member", Password: "test-password"}, false); err != nil {
		t.Fatal(err)
	}
	member := login("member", "")
	first := xiaomi.Device{Hardware: "OH1P", DeviceID: "one"}
	second := xiaomi.Device{Hardware: "OH2P", DeviceID: "two"}
	sync := func(ds ...xiaomi.Device) {
		t.Helper()
		if err := a.discover(t.Context(), ds); err != nil {
			t.Fatal(err)
		}
	}
	sync(first, second)
	x, y := a.speakers[0].ID, a.speakers[1].ID
	edit := func(want int, who, action string, ids ...string) {
		t.Helper()
		data, _ := json.Marshal(deviceEdit{Action: action, IDs: ids, Name: "书房"})
		w := request(t, a, "devices", string(data), who)
		if w.Code != want {
			t.Fatalf("%s got %d, want %d: %s", action, w.Code, want, w.Body)
		}
	}
	check := func(who, def string, hidden ...string) {
		t.Helper()
		var state struct {
			DeviceChoice   deviceChoice
			RemovedDevices map[string]string
		}
		if err := json.Unmarshal(request(t, a, "state", "", who).Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		if state.DeviceChoice.Default != def || !slices.Equal(state.DeviceChoice.Hidden, hidden) || who == member && state.RemovedDevices != nil {
			t.Fatalf("unexpected preferences %+v", state)
		}
	}
	edit(401, "", "remove", x)
	edit(403, member, "remove", x)
	edit(403, member, "restore", x)
	edit(403, member, "rename", x)
	edit(409, admin, "remove", "local")
	edit(200, admin, "default", x)
	edit(200, member, "default", y)
	edit(200, member, "hide", x)
	check(admin, x)
	check(member, y, x)
	edit(200, admin, "rename", x)
	edit(409, admin, "remove", x, "missing")
	check(admin, x)
	edit(200, admin, "remove", x)
	check(admin, "")
	check(member, y, x)
	sync(second)
	a, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sync(first, second)
	check(member, y, x)
	owner := a.members.profiles()[0]
	if len(a.state(owner)["rooms"].([]view)) != 1 || !a.removed(x) {
		t.Fatal("resync resurrected a removed device")
	}
	edit(200, admin, "restore", x)
	if rooms := a.state(owner)["rooms"].([]view); len(rooms) != 2 || rooms[0].Name != "书房" {
		t.Fatal("restore or rename lost")
	}
	edit(200, member, "show", x)
	check(member, y)
	edit(200, member, "clear", y)
	check(member, "")
}

func TestDeviceRemovalGuards(t *testing.T) {
	a, err := New(Config{Demo: true})
	if err != nil {
		t.Fatal(err)
	}
	u := a.members.profiles()[0]
	both := deviceEdit{Action: "remove", IDs: []string{"living", "study"}}
	if err := a.action(t.Context(), "study", u.ID, player.Action{Kind: "resume"}); err != nil {
		t.Fatal(err)
	}
	if a.editDevices(both, u) == nil || a.room("living") == nil {
		t.Fatal("partially removed a playing batch")
	}
	if err := a.action(t.Context(), "study", u.ID, player.Action{Kind: "pause"}); err != nil {
		t.Fatal(err)
	}
	a.group = &playGroup{members: []string{"study"}}
	if a.editDevices(both, u) == nil {
		t.Fatal("removed group member")
	}
	a.group = nil
	a.cfg.Dir = t.TempDir()
	a.cfg.Demo = false
	if err := os.Mkdir(a.deviceFile(), 0700); err != nil {
		t.Fatal(err)
	}
	if a.editDevices(both, u) == nil || a.room("study") == nil {
		t.Fatal("failed save changed live state")
	}
	a.cfg.Demo = true
	if err := a.editDevices(both, u); err != nil {
		t.Fatal(err)
	}
	available, err := a.available(t.Context())
	if err != nil || len(available) != 0 || a.room("living") != nil || a.action(t.Context(), "study", u.ID, player.Action{Kind: "resume"}) == nil {
		t.Fatal("removed device still controllable")
	}
}
