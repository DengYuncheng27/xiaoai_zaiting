package home

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"zaiting/internal/media"
	"zaiting/internal/output"
	"zaiting/internal/player"
)

type testDesktop struct{}

func (testDesktop) Execute(context.Context, output.Command, io.Reader) (output.Reply, error) {
	return output.Reply{}, nil
}
func (testDesktop) Close() {}

func TestPairedPlayers(t *testing.T) {
	pair := output.Pair{ID: "out-room", Name: "电脑音响", Kind: "windows", Level: 51, Secret: strings.Repeat("c1", 32)}
	h, err := output.New([]output.Pair{pair})
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Origin: origin, Dir: t.TempDir(), MiPlay: &media.MiPlay{Outputs: h}}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Attach(func(id, hardware string) player.Device { t.Fatal("desktop routed through Xiaomi"); return nil }, http.NotFoundHandler()); err != nil {
		t.Fatal(err)
	}
	if len(a.speakers) != 0 || a.room(pair.ID) == nil {
		t.Fatal("desktop registration")
	}
	token, err := a.members.signin(keys{Name: "Owner", Password: "test-password", Setup: a.members.code}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	admin := cookieName + "=" + token
	state := func() string { return request(t, a, "state", "", admin).Body.String() }
	if s := state(); !strings.Contains(s, `"offline":true`) || !strings.Contains(s, `"output":"windows"`) || strings.Contains(s, pair.Secret) {
		t.Fatal("invalid offline state")
	}
	if strings.Contains(request(t, a, "state", "", "").Body.String(), pair.Name) {
		t.Fatal("room revealed before authentication")
	}
	if request(t, a, "speaker", `{"id":"out-room","voice":false}`, admin).Code == 200 {
		t.Fatal("voice attached to desktop")
	}
	if request(t, a, "action", `{"room":"out-room","kind":"volume","value":35}`, admin).Code != 409 {
		t.Fatal("offline volume accepted")
	}
	srv := httptest.NewServer(a.Handler(http.NotFoundHandler()))
	defer srv.Close()
	defer h.Close()
	addr := srv.Listener.Addr().String()
	go func() {
		_ = output.Receive(t.Context(), addr, strings.TrimPrefix(origin, "http://"), pair.ID, pair.Secret, testDesktop{})
	}()
	for end := time.Now().Add(3 * time.Second); !h.List()[0].Online; {
		if time.Now().After(end) {
			t.Fatal("paired client failed to reach app")
		}
		time.Sleep(time.Millisecond)
	}
	if s := state(); strings.Contains(s, `"offline":true`) || !strings.Contains(s, `"volume":51`) {
		t.Fatal("invalid connected state")
	}
	if ids, err := a.available(t.Context()); err != nil || !slices.Equal(ids, []string{pair.ID}) {
		t.Fatal("computer unavailable without discovery", err)
	}
	if request(t, a, "action", `{"room":"out-room","kind":"volume","value":35}`, admin).Code != 200 {
		t.Fatal("idle volume")
	}
	if !strings.Contains(state(), `"volume":35`) {
		t.Fatal("idle volume not reflected")
	}
	edit := groupEdit{Members: []string{pair.ID}, Source: pair.ID}
	if err := a.changeGroup(t.Context(), "owner", edit); err != nil {
		t.Fatal(err)
	}
	if err := a.action(t.Context(), pair.ID, "owner", player.Action{Kind: "volume", Value: 1}); err != errChangedGroup {
		t.Fatal("member bypassed group")
	}
	if err := a.changeGroup(t.Context(), "owner", groupEdit{Group: a.group.id, Members: []string{}}); err != nil {
		t.Fatal(err)
	}
	if a.room(pair.ID) == nil || len(a.speakers) != 0 {
		t.Fatal("lost standalone room")
	}
}
