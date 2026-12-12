//go:build speakercheck

package home

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
	"zaiting/internal/media"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

// TestSingleSpeaker is NEVER built into the service or the default test
// suite. It uses read-only account storage and an in-memory queue. Only
// a unique target can receive the short trial. The interrupt mode needs
// specific permission to replace current media, which may not be resumable.
func TestSingleSpeaker(t *testing.T) {
	name, model, mode := os.Getenv("TRIAL_SPEAKER"), os.Getenv("TRIAL_MODEL"), os.Getenv("TRIAL_MODE")
	if name == "" || model == "" || (mode != "inspect" && mode != "play" && mode != "interrupt") {
		t.Skip("provide exact target and trial mode")
	}
	origin := os.Getenv("TRIAL_ORIGIN")
	a, err := New(Config{Dir: "/data", Origin: origin})
	if err != nil {
		t.Fatal("cannot initialise")
	}
	var targets []speaker
	for _, d := range a.speakers {
		if strings.EqualFold(d.Name, name) && d.Hardware == model {
			targets = append(targets, d)
		}
	}
	if len(targets) != 1 {
		t.Fatal("expected exactly one matching device")
	}
	d := targets[0]
	ctx, cancel := context.WithTimeout(t.Context(), 65*time.Second)
	defer cancel()
	read := func(label string) (xiaomi.PlayStatus, error) {
		c, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		p, e := a.mi.PlayStatus(c, d.Device)
		fmt.Printf("%s ok=%v status=%d own=%v has_media=%v position_ms=%d duration_ms=%d volume=%d\n", label, e == nil, p.Status, p.AudioID == xiaomi.OurAudioID, p.HasMedia(), p.Position, p.Duration, p.Volume)
		return p, e
	}
	before, e := read("before")
	if e != nil {
		t.Fatal("cannot read speaker status")
	}
	if mode == "inspect" {
		return
	}
	if (before.Playing() && mode != "interrupt") || before.Volume < 0 || before.Volume > 100 {
		t.Fatal("not idle or no reliable volume reading")
	}
	if !strings.HasSuffix(origin, ":18563") {
		t.Fatal("use the isolated trial port")
	}
	l, e := net.Listen("tcp", ":18563")
	if e != nil {
		t.Fatal("cannot bind trial port")
	}
	hub := &media.Hub{Origin: origin}
	a.streams = hub
	// Only serve temporary media URLs. No web, login or control endpoint.
	handler := a.Handler(http.NotFoundHandler())
	srv := http.Server{ReadHeaderTimeout: 4 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		fmt.Printf("trial request method=%s local=%v host_matches=%v stream=%v range=%v\n", r.Method, local(host), r.Host == a.host, strings.HasPrefix(r.URL.Path, "/stream/"), r.Header.Get("Range") != "")
		if !strings.HasPrefix(r.URL.Path, "/stream/") {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	})}
	go srv.Serve(l)
	defer srv.Close()
	time.Sleep(1500 * time.Millisecond)
	device := media.New(a.mi, hub, a.Resolve, d.Device, d.Hardware)
	defer device.Release()
	p, e := player.Open(a.lib, device, "")
	if e != nil {
		t.Fatal("room error")
	}
	vol := min(15, max(before.Volume, 6))
	if vol != before.Volume {
		if e := device.Volume(ctx, vol); e != nil {
			t.Fatal("temporary volume failed")
		}
		defer func() {
			c, done := context.WithTimeout(context.Background(), 6*time.Second)
			defer done()
			if e := device.Volume(c, before.Volume); e != nil {
				t.Error("volume restore failed")
			}
			time.Sleep(350 * time.Millisecond)
			after, e := read("restored")
			if e != nil || after.Volume != before.Volume {
				t.Error("check volume restoration")
			}
		}()
	}
	defer func() {
		after, e := read("cleanup")
		if e != nil || after.AudioID == xiaomi.OurAudioID || (after.AudioID == "" && after.Playing()) {
			c, done := context.WithTimeout(context.Background(), 8*time.Second)
			defer done()
			if e := a.mi.PlayerOp(c, d.Device, "pause"); e != nil {
				t.Log("pause not acknowledged")
			}
			if e := a.mi.PlayerOp(c, d.Device, "stop"); e != nil {
				t.Log("stop not acknowledged")
			}
			time.Sleep(500 * time.Millisecond)
			stop, e := read("stopped")
			if e != nil || stop.Playing() {
				t.Error("stop not confirmed")
			}
		}
	}()
	start := time.Now()
	e = p.Do(ctx, a.members.adminID(), player.Action{Kind: "speak", Query: "播放邓紫棋的泡沫"})
	if e != nil {
		t.Fatal("start:", player.Message(e))
	}
	fmt.Println("confirmed_start_ms", time.Since(start).Milliseconds())
	time.Sleep(1500 * time.Millisecond)
	playing, e := read("playing")
	if e != nil || !playing.Playing() || (playing.AudioID != "" && playing.AudioID != xiaomi.OurAudioID) {
		t.Fatal("did not confirm first stream")
	}
	start = time.Now()
	if e := p.Do(ctx, a.members.adminID(), player.Action{Kind: "seek", Value: 131000}); e != nil {
		t.Fatal("seek:", player.Message(e))
	}
	fmt.Printf("confirmed_seek_ms=%d player_position_ms=%d\n", time.Since(start).Milliseconds(), p.Status().Position)
	time.Sleep(1700 * time.Millisecond)
	moved, e := read("jumped")
	if e != nil || !moved.Playing() || (moved.AudioID != "" && moved.AudioID != xiaomi.OurAudioID) {
		t.Fatal("did not confirm second stream")
	}
	if moved.Duration > 0 && playing.Duration > 0 && moved.Duration > playing.Duration-120000 {
		t.Error("speaker still reports original length")
	}
}
