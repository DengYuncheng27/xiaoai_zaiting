package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zaiting/internal/output"
)

func TestEnumerationAndReconnect(t *testing.T) {
	makeRow := func(uid, label string) destination {
		row, ok := endpoint("@" + hex.EncodeToString([]byte(uid)) + "\t" + hex.EncodeToString([]byte(label)) + "\tusb")
		if !ok {
			t.Fatal("missing endpoint")
		}
		return row
	}
	for _, s := range []string{"@01\tff\tusb", "@zz\t3131\tusb", "@01\t0a\tusb", "@\t61\tusb", "0\t61\tusb"} {
		if _, ok := endpoint(s); ok {
			t.Fatal("invalid row accepted")
		}
	}
	a, b := makeRow("stable-a", "  USB\n\t音箱 "), makeRow("stable-b", "USB 音箱")
	if a.Key == b.Key || a.Name != "USB 音箱" || len(a.Key) != 32 {
		t.Fatal("identity or whitespace")
	}
	list := []destination{a, b}
	var anchor anchor
	anchor.mark(list, "USB 音箱", "")
	if anchor.Key != "" {
		t.Fatal("ambiguous legacy name")
	}
	anchor.mark(list[:1], "USB 音箱", "")
	if !list[0].Primary {
		t.Fatal("missing anchor")
	}
	list = []destination{b, makeRow("stable-a", "已重命名")}
	anchor.mark(list, "USB 音箱", "")
	if list[0].Primary || !list[1].Primary {
		t.Fatal("primary moved to new device")
	}
	ctx := t.Context()
	var started, stopped atomic.Int32
	m := monitor{active: map[string]playerLink{}, start: func(c context.Context, d destination) {
		started.Add(1)
		<-c.Done()
		stopped.Add(1)
	}}
	m.update(ctx, list)
	m.update(ctx, list)
	m.update(ctx, list[1:])
	m.update(ctx, list)
	m.update(ctx, nil)
	m.wg.Wait()
	if started.Load() != 3 || stopped.Load() != 3 {
		t.Fatal("hotplug duplicated or dropped a receiver")
	}
}

// Uses a private loopback server. Do not open an arbitrary discovered output:
// select a configured test device only, by its original name or mirror ID.
func TestWatchedReceiver(t *testing.T) {
	helper := os.Getenv("ZAITING_TEST_RENDERER")
	name := os.Getenv("ZAITING_TEST_OUTPUT")
	mirror := os.Getenv("ZAITING_TEST_AIRPLAY_MIRROR")
	long := mirror != "" && os.Getenv("ZAITING_TEST_AIRPLAY_LONG") == "1"
	if helper == "" || name == "" {
		t.Skip("opt-in native test")
	}
	decoder, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	pair := output.Pair{ID: "out-probe", Kind: "mac", Name: "测试输出", Secret: strings.Repeat("ab", 32)}
	h, err := output.New([]output.Pair{pair})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	defer h.Close()
	hold, frames := 2500*time.Millisecond, 244
	if long {
		// Exercise two mDNS cache renewal cycles while the receiver plays
		// a silent MP3. A reconnect with the same device ID is not enough.
		hold, frames = 5*time.Minute, 12000
	}
	ctx, cancel := context.WithTimeout(t.Context(), hold+29*time.Second)
	defer cancel()
	addr := srv.Listener.Addr().String()
	r := renderer{settings: settings{ID: pair.ID, Secret: pair.Secret, Host: addr, Address: addr, Device: name, FFmpeg: decoder, Discover: true, Network: mirror != ""}, helper: helper}
	done := make(chan error, 1)
	go func() { done <- r.monitor(ctx, filepath.Join(t.TempDir(), "receiver.json")) }()
	var selected output.Info
	for limit := time.Now().Add(12 * time.Second); selected.ID == ""; {
		for _, d := range h.Inventory() {
			if d.Online && (mirror == "" && d.ID == pair.ID && d.Bus != "" || mirror != "" && d.Bus == "airplay" && d.Mirror == mirror) {
				selected = d
				break
			}
		}
		if time.Now().After(limit) {
			t.Fatal("selected device not discovered")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Log("found", len(h.Inventory()), "destinations, selected transport", selected.Bus)
	id := selected.ID
	if !selected.Added {
		if err := h.Change(ctx, output.Edit{ID: id, Add: true}); err != nil {
			t.Fatal(err)
		}
		if err := h.Volume(ctx, id, "", 8); err != nil {
			t.Fatal(err)
		}
	}
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0})
	duration, err := h.Prepare(ctx, id, "watch", bytes.Repeat(frame, frames))
	if err != nil || duration < hold+2*time.Second {
		t.Fatal("prepare", err, duration)
	}
	if err = h.Start(ctx, id, "watch", time.Now().Add(350*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); ; {
		time.Sleep(min(time.Second, hold-time.Since(start)))
		if _, ok := h.Level(id, "watch"); !ok {
			t.Fatal("lost playback after", time.Since(start))
		}
		if time.Since(start) >= hold {
			break
		}
	}
	h.Stop(id, "watch")
	if !h.Idle(id) {
		t.Fatal("lease not released")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("receiver failed to stop")
	}
}
