package media

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"zaiting/internal/output"
)

type fakeOutput struct {
	mu                        sync.Mutex
	t0                        time.Time
	loads, stops, size, level int
	epoch                     time.Time
}

func (f *fakeOutput) Close() {}
func (f *fakeOutput) Execute(_ context.Context, q output.Command, r io.Reader) (output.Reply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch q.Op {
	case "load":
		n, err := io.Copy(io.Discard, r)
		if err != nil || n != int64(q.Bytes) {
			return output.Reply{}, output.ErrPlayback
		}
		f.loads++
		f.size = q.Bytes
		return output.Reply{Frames: 48000 * 20}, nil
	case "ping":
		return output.Reply{Time: time.Since(f.t0).Microseconds()}, nil
	case "sync":
		f.epoch = f.t0.Add(time.Duration(q.Epoch) * time.Microsecond)
		f.level = q.Level
	case "stop":
		f.stops++
		f.epoch = time.Time{}
	}
	return output.Reply{}, nil
}

type testCast struct {
	mu         sync.Mutex
	epoch      time.Time
	key        string
	members    []string
	volume     map[string]int
	plays      int
	allowClock bool
}

func (c *testCast) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := r.Header.Get("X-Stream")
	cmd := strings.TrimPrefix(r.URL.Path, "/v1/")
	if cmd != "play" && k != c.key {
		w.WriteHeader(404)
		return
	}
	switch cmd {
	case "play", "members":
		ids := strings.Split(r.Header.Get("X-Members"), ",")
		for _, id := range ids {
			if id != "x1" && id != "x2" {
				w.WriteHeader(409)
				return
			}
		}
		c.members = ids
		if cmd == "play" {
			if r.ContentLength <= 0 {
				w.WriteHeader(422)
				return
			}
			_, _ = io.Copy(io.Discard, r.Body)
			c.plays++
			c.key = k
			c.epoch = time.Now().Add(300 * time.Millisecond)
		}
	case "stop":
		c.key = ""
		c.members = nil
	case "status":
	case "volume":
		for _, id := range c.members {
			if r.Header.Get("X-Member") == "" || r.Header.Get("X-Member") == id {
				c.volume[id] = 38
			}
		}
	default:
		w.WriteHeader(400)
		return
	}
	s := castState{Levels: map[string]int{}, Frames: map[string]uint64{}, Members: c.members}
	for _, id := range c.members {
		s.Levels[id] = c.volume[id]
		s.Frames[id] = 9
	}
	if c.allowClock {
		us := time.Until(c.epoch).Microseconds()
		s.StartInUS = &us
	}
	_ = json.NewEncoder(w).Encode(s)
}

func newRig(t *testing.T) (*MiPlay, *testCast, []*fakeOutput) {
	t.Helper()
	cast := &testCast{volume: map[string]int{"x1": 21, "x2": 29}, allowClock: true}
	origin := httptest.NewServer(cast)
	t.Cleanup(origin.Close)
	b, err := NewMiPlay(origin.URL, strings.Repeat("t", 32))
	if err != nil {
		t.Fatal(err)
	}
	pairs := []output.Pair{
		{ID: "out-win", Kind: "windows", Name: "USB", Level: 60, Secret: strings.Repeat("aa", 32)},
		{ID: "out-mac", Kind: "mac", Name: "内置", Level: 18, Secret: strings.Repeat("bb", 32)},
	}
	b.Outputs, err = output.New(pairs)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(b.Outputs)
	t.Cleanup(srv.Close)
	t.Cleanup(b.Outputs.Close)
	addr := srv.Listener.Addr().String()
	var fs []*fakeOutput
	for i, p := range pairs {
		f := &fakeOutput{t0: time.Now().Add(-time.Hour * time.Duration(i+1))}
		fs = append(fs, f)
		go func() { _ = output.Receive(t.Context(), addr, addr, p.ID, p.Secret, f) }()
		for end := time.Now().Add(3 * time.Second); !b.Outputs.List()[i].Online; {
			if time.Now().After(end) {
				t.Fatal("pair timeout")
			}
			time.Sleep(time.Millisecond)
		}
	}
	return b, cast, fs
}

func TestEveryOutputCombination(t *testing.T) {
	b, _, fs := newRig(t)
	ctx := t.Context()
	for mask := 1; mask < 16; mask++ {
		members := []string{}
		for i, id := range []string{"x1", "x2", "out-win", "out-mac"} {
			if mask&(1<<i) != 0 {
				members = append(members, id)
			}
		}
		g := b.Group(members, nil)
		if _, err := g.send(ctx, clip(600), 1010); err != nil {
			t.Fatal(members, err)
		}
		if len(g.Levels()) != len(members) {
			t.Fatal(members, g.Levels())
		}
		if err := g.Volume(ctx, 38); err != nil {
			t.Fatal(err)
		}
		if err := g.MemberVolume(ctx, members[0], 38); err != nil {
			t.Fatal(err)
		}
		if mask&12 == 12 {
			fs[0].mu.Lock()
			fs[1].mu.Lock()
			if fs[0].epoch.Sub(fs[1].epoch).Abs() > 12*time.Millisecond || fs[0].size != fs[1].size {
				t.Error("different desktop origins or payload")
			}
			fs[1].mu.Unlock()
			fs[0].mu.Unlock()
		}
		if f, err := g.Report(ctx); err != nil || !f.Playing || f.Position < 960 || f.Position > 1130 || f.Volume != 38 {
			t.Fatal(members, err, f)
		}
		if err := g.Pause(ctx); err != nil {
			t.Fatal(err)
		}
		g.Release()
	}
}

func TestIndependentDesktopAndMixedEdits(t *testing.T) {
	b, c, fs := newRig(t)
	ctx := t.Context()
	g := b.Group([]string{"x1", "out-mac"}, nil)
	solo := b.Group([]string{"out-win"}, nil)
	if _, err := g.send(ctx, clip(600), 0); err != nil {
		t.Fatal(err)
	}
	defer g.Release()
	if _, err := solo.send(ctx, clip(600), 0); err != nil {
		t.Fatal(err)
	}
	if err := solo.Volume(ctx, 39); err != nil {
		t.Fatal(err)
	}
	if err := g.MemberVolume(ctx, "out-mac", 11); err != nil {
		t.Fatal(err)
	}
	if f, err := solo.Report(ctx); err != nil || f.Volume != 39 {
		t.Fatal(err, f)
	}
	solo.Release()
	for _, ids := range [][]string{{"x1", "x2", "out-win", "out-mac"}, {"out-mac", "x2"}, {"out-mac"}, {"out-mac", "out-win"}} {
		if err := g.ChangeMembers(ctx, ids); err != nil {
			t.Fatal(ids, err)
		}
		if !sameMembers(g.members, ids) || len(g.Levels()) != len(ids) {
			t.Fatal(ids, g.Levels())
		}
	}
	c.mu.Lock()
	if c.plays != 1 || len(c.members) > 0 {
		t.Error("restarted or retained Xiaomi cast")
	}
	c.mu.Unlock()
	fs[1].mu.Lock()
	if fs[1].loads != 1 || fs[1].level != 11 {
		t.Error("restarted unchanged renderer or lost individual gain")
	}
	fs[1].mu.Unlock()
	g.mixed.epoch = time.Now().Add(-4 * time.Second)
	if err := g.ChangeMembers(ctx, []string{"x2", "out-win", "out-mac"}); err != nil {
		t.Fatal(err)
	}
	if r, err := g.Report(ctx); err != nil || r.Position < 3950 {
		t.Fatal("rejoining first Xiaomi lost the playhead", r, err)
	}
	if _, err := g.send(ctx, clip(600), 2100); err != nil {
		t.Fatal("seek", err)
	}
	if err := g.ChangeMembers(ctx, []string{"x2"}); err != nil {
		t.Fatal(err)
	}
	if err := g.ChangeMembers(ctx, []string{"x2", "out-win"}); err != nil {
		t.Fatal(err)
	}
	if err := g.ChangeMembers(ctx, []string{"unknown", "out-win"}); err == nil || !slices.Contains(g.members, "x2") {
		t.Fatal("invalid edit committed")
	}
	if err := g.Pause(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopReconnectAfterSkip(t *testing.T) {
	b, _, _ := newRig(t)
	ctx := t.Context()
	g := b.Group([]string{"x1", "out-win"}, nil)
	if _, err := g.send(ctx, clip(700), 0); err != nil {
		t.Fatal(err)
	}
	defer g.Release()
	b.Outputs.Close()
	if _, err := g.send(ctx, clip(300), 0); err != nil {
		t.Fatal("offline member blocked skip", err)
	}
	if len(g.Levels()) != 1 {
		t.Fatal("disconnected member reported online")
	}
	srv := httptest.NewServer(b.Outputs)
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	f := &fakeOutput{t0: time.Now().Add(-time.Hour)}
	go func() { _ = output.Receive(ctx, addr, addr, "out-win", strings.Repeat("aa", 32), f) }()
	for end := time.Now().Add(2 * time.Second); !b.Outputs.Idle("out-win"); {
		if time.Now().After(end) {
			t.Fatal("reconnect timeout")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := g.Report(ctx); err != nil || len(g.Levels()) != 2 {
		t.Fatal("did not rejoin", err)
	}
	f.mu.Lock()
	if f.size != len(clip(300).data) || f.epoch.Sub(g.mixed.epoch).Abs() > 12*time.Millisecond {
		t.Error("stale song or timestamp")
	}
	f.mu.Unlock()
}

func TestMissingClockFailsClosed(t *testing.T) {
	b, c, _ := newRig(t)
	c.mu.Lock()
	c.allowClock = false
	c.mu.Unlock()
	g := b.Group([]string{"x1", "out-mac"}, nil)
	if _, err := g.send(t.Context(), clip(600), 0); err == nil {
		t.Fatal("mixed output without clock")
	}
	if g.stream != "" {
		t.Fatal("failed stream active")
	}
	c.mu.Lock()
	if c.key != "" {
		t.Error("orphan cast")
	}
	c.mu.Unlock()
}
