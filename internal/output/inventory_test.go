package output

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestComputerCatalog(t *testing.T) {
	dir := t.TempDir()
	h, err := Open(dir)
	if err != nil || h.HasPairs() {
		t.Fatal("initial catalog", err)
	}
	p, err := h.PairComputer("书房", "windows")
	if err != nil || len(p.Secret) != 64 || !h.HasPairs() || h.Visible(p.ID) {
		t.Fatal("pair", err)
	}
	if _, err = h.PairComputer("书房", "windows"); err == nil {
		t.Fatal("ambiguous pair")
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	defer h.Close()
	addr := srv.Listener.Addr().String()
	endpoint := Endpoint{Key: strings.Repeat("c4", 16), Bus: "bluetooth", Name: "Bluetooth Music"}
	f := &testRenderer{start: time.Now().Add(-time.Minute)}
	connect := func(ep Endpoint) context.CancelFunc {
		ctx, cancel := context.WithCancel(t.Context())
		go func() { _ = ReceiveEndpoint(ctx, addr, addr, p.ID, p.Secret, &ep, f) }()
		return cancel
	}
	wait := func(online bool) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); ; {
			list := h.Inventory()
			if len(list) == 1 && list[0].Online == online {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("registration did not settle %v", list)
			}
			time.Sleep(time.Millisecond * 10)
		}
	}
	stop := connect(endpoint)
	defer stop()
	wait(true)
	if len(h.List()) != 0 || h.Inventory()[0].Added || h.Inventory()[0].Computer != "书房" {
		t.Fatal("unsolicited room")
	}
	if _, err := os.Stat(filepath.Join(dir, "output-settings.json")); !os.IsNotExist(err) {
		t.Fatal("saved without consent")
	}
	id := h.Inventory()[0].ID
	if data, _ := json.Marshal(h.Inventory()); strings.Contains(string(data), endpoint.Key) || strings.Contains(string(data), p.Secret) {
		t.Fatal("private identifier")
	}
	ctx := t.Context()
	alias := "阳台"
	if h.Change(ctx, Edit{ID: id, Alias: &alias}) == nil || h.Change(ctx, Edit{ID: id, Add: true, Alias: &alias}) != nil || !h.Visible(id) {
		t.Fatal("pin")
	}
	if _, err = h.Prepare(ctx, id, "clock", []byte("mp3")); err != nil {
		t.Fatal(err)
	}
	epoch := time.Now().Add(200 * time.Millisecond)
	if h.Start(ctx, id, "clock", epoch) != nil {
		t.Fatal("start")
	}
	offset := -145
	if err = h.Change(ctx, Edit{ID: id, Offset: &offset}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	actual := f.epoch
	f.mu.Unlock()
	want := epoch.Add(-145 * time.Millisecond).Sub(f.start).Microseconds()
	if actual-want < -8000 || actual-want > 8000 {
		t.Fatal("wrong live adjustment", actual-want)
	}
	invalid := 1001
	if !errors.Is(h.Change(ctx, Edit{ID: id, Offset: &invalid}), ErrSettings) {
		t.Fatal("out-of-range offset")
	}
	if h.Volume(ctx, id, "clock", 13) != nil {
		t.Fatal("volume")
	}
	h.Stop(id, "clock")
	stop()
	wait(false)
	reconnect := connect(Endpoint{Key: endpoint.Key, Bus: endpoint.Bus, Name: "Renamed by OS"})
	defer reconnect()
	wait(true)
	if len(h.List()) != 1 || h.List()[0].Name != alias || h.List()[0].ID != id {
		t.Fatal("reconnected under a new room")
	}
	hidden := true
	if h.Change(ctx, Edit{ID: id, Hidden: &hidden}) != nil || h.Visible(id) || len(h.List()) != 0 {
		t.Fatal("hide")
	}
	restored, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if len(restored.Inventory()) != 1 || restored.Visible(id) {
		t.Fatal("bad restore")
	}
	if restored.Change(ctx, Edit{ID: id, Add: true}) != nil {
		t.Fatal("restore hidden")
	}
	d := restored.List()[0]
	if d.Level != 13 || d.Offset != -145 || d.Name != "阳台" || d.Online || d.ID != id {
		t.Fatal("metadata lost", d)
	}
}

func TestEndpointBoundaries(t *testing.T) {
	h, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := h.PairComputer("Mac", "mac")
	if err != nil {
		t.Fatal(err)
	}
	k := strings.Repeat("f", 32)
	for _, ep := range []Endpoint{
		{Key: k, Name: "PC", Bus: "builtin", Primary: true},
		{Key: k, Name: "PC", Bus: "audio", Mirror: k[:16]},
		{Key: k, Name: "PC", Bus: "url"},
		{Key: "wrong", Name: "PC", Bus: "audio"},
		{Key: k, Name: "a\nb", Bus: "audio"},
	} {
		if h.register(p.ID, ep) != nil {
			t.Fatal("bad registration", ep)
		}
	}
	ep := Endpoint{Key: k, Name: "Air", Bus: "airplay"}
	if h.register(p.ID, ep) == nil {
		t.Fatal("airplay failed")
	}
	ep.Bus = "audio"
	if h.register(p.ID, ep) != nil {
		t.Fatal("protocol reassignment")
	}
}
