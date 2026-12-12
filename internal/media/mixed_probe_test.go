package media

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zaiting/internal/output"
)

// Explicit opt-in. Run with a separate loopback sender and temporary
// receiver pairings. No music account, household queue or volume write.
// The two bound MiPlay speakers will switch source to silence.
func TestMixedPhysicalSilence(t *testing.T) {
	dir := os.Getenv("ZAITING_MIXED_PROBE")
	if dir == "" {
		t.Skip("needs two test receivers and two explicit speaker IDs")
	}
	read := func(name string) string {
		b, e := os.ReadFile(filepath.Join(dir, name))
		if e != nil {
			t.Fatal("missing test input")
		}
		return strings.TrimSpace(string(b))
	}
	var ids []string
	if json.Unmarshal([]byte(read("speakers.json")), &ids) != nil || len(ids) != 2 || ids[0] == ids[1] {
		t.Fatal("two bound speakers required")
	}
	b, err := NewMiPlay("http://127.0.0.1:"+read("sender.port"), read("sender.key"))
	if err != nil {
		t.Fatal(err)
	}
	b.Outputs, err = output.Open(dir)
	if err != nil || len(b.Outputs.List()) != 2 {
		t.Fatal("need two temporary pairings")
	}
	for _, d := range b.Outputs.List() {
		if d.Level != 0 {
			t.Fatal("test computer volume must be zero")
		}
	}
	srv := httptest.NewServer(b.Outputs)
	defer srv.Close()
	defer b.Outputs.Close()
	if err = os.WriteFile(filepath.Join(dir, "output.addr"), []byte(srv.Listener.Addr().String()), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	pcs := []string{}
	for _, d := range b.Outputs.List() {
		pcs = append(pcs, d.ID)
		for end := time.Now().Add(25 * time.Second); ; {
			if _, ok := b.Outputs.Level(d.ID, ""); ok {
				break
			}
			if time.Now().After(end) {
				t.Fatal("test renderer not connected")
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	ready, err := b.Devices(ctx)
	if err != nil || !slices.Contains(ready, ids[0]) || !slices.Contains(ready, ids[1]) {
		t.Fatal("missing selected Xiaomi receivers")
	}
	check := func(g *Group, n int) {
		t.Helper()
		for i := 0; i < n; i++ {
			time.Sleep(450 * time.Millisecond)
			status, e := g.Report(ctx)
			if e != nil || !status.Playing || len(g.Levels()) != len(g.members) {
				t.Fatal("missing active receiver", e)
			}
		}
		for _, id := range g.mixed.pcs {
			feedback, ok := b.Outputs.Timing(id, g.stream)
			if !ok {
				t.Fatal("lost timing")
			}
			t.Logf("native feedback: error=%d us jumps=%d underruns=%d", feedback.Error, feedback.Jumps, feedback.XRuns)
		}
		t.Logf("confirmed %d devices, elapsed=%d ms", len(g.members), g.mixed.result(castState{}).Elapsed)
	}
	for _, id := range pcs {
		g := b.Group([]string{id}, nil)
		if _, err = g.send(ctx, clip(360), 1300); err != nil {
			t.Fatal(err)
		}
		check(g, 3)
		if err = g.Pause(ctx); err != nil {
			t.Fatal(err)
		}
	}
	g := b.Group(slices.Concat(ids, pcs), nil)
	defer g.Release()
	play := func(pos int64) {
		t.Helper()
		if _, err = g.send(ctx, clip(1200), pos); err != nil {
			t.Fatal(err)
		}
		if until := time.Until(g.mixed.epoch); until < 50*time.Millisecond {
			t.Fatal("late start", until)
		} else {
			t.Log("playout lead", until)
		}
		check(g, 7)
	}
	play(0)
	for _, members := range [][]string{{ids[0], pcs[0]}, slices.Concat(ids, pcs)} {
		if err = g.ChangeMembers(ctx, members); err != nil {
			t.Fatal(err)
		}
		check(g, 4)
	}
	play(4400)
	if err = g.ChangeMembers(ctx, pcs); err != nil {
		t.Fatal(err)
	}
	check(g, 3)
	if err = g.Pause(ctx); err != nil {
		t.Fatal(err)
	}
}
