package output

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type testRenderer struct {
	mu          sync.Mutex
	start       time.Time
	data        []byte
	epoch       int64
	gain, stops int
}

func (f *testRenderer) Execute(_ context.Context, q Command, r io.Reader) (Reply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch q.Op {
	case "load":
		f.data, _ = io.ReadAll(r)
		return Reply{Frames: 480000}, nil
	case "sync":
		f.epoch = q.Epoch
		f.gain = q.Level
	case "ping":
		return Reply{Time: time.Since(f.start).Microseconds()}, nil
	case "stop":
		f.stops++
		f.data = nil
	case "probe":
	default:
		return Reply{}, ErrPlayback
	}
	return Reply{}, nil
}
func (f *testRenderer) Close() {}

func TestPairedChannel(t *testing.T) {
	ctx := t.Context()
	pair := Pair{ID: "out-test", Name: "桌面", Kind: "windows", Secret: strings.Repeat("32", 32), Level: 33}
	h, err := New([]Pair{pair})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	defer h.Close()
	addr := srv.Listener.Addr().String()
	f := &testRenderer{start: time.Now().Add(-5 * time.Second)}
	// Unknown IDs, browser requests and a wrong private key never register.
	for _, id := range []string{pair.ID, "out-missing"} {
		if Receive(ctx, addr, addr, id, strings.Repeat("01", 32), f) == nil || h.List()[0].Online {
			t.Fatal("unpaired receiver registered")
		}
	}
	req, _ := http.NewRequest("GET", srv.URL+Path+pair.ID, nil)
	req.Header.Set("Origin", srv.URL)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", protocol)
	rsp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rsp.Body.Close()
	if rsp.StatusCode != 404 {
		t.Fatal(rsp.StatusCode)
	}
	done := make(chan error, 1)
	go func() { done <- Receive(ctx, addr, addr, pair.ID, pair.Secret, f) }()
	for deadline := time.Now().Add(3 * time.Second); !h.List()[0].Online; {
		select {
		case err := <-done:
			t.Fatal(err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("not paired")
		}
		time.Sleep(time.Millisecond)
	}
	audio := bytes.Repeat([]byte{0, 10, 20, 255}, 300000)
	length, err := h.Prepare(ctx, pair.ID, "first", audio)
	if err != nil || length != 10*time.Second {
		t.Fatal(err, length)
	}
	when := time.Now().Add(600 * time.Millisecond)
	if err = h.Start(ctx, pair.ID, "first", when); err != nil {
		t.Fatal(err)
	}
	if err = h.Volume(ctx, pair.ID, "first", 51); err != nil {
		t.Fatal(err)
	}
	h.Stop(pair.ID, "stale")
	f.mu.Lock()
	if !bytes.Equal(f.data, audio) || f.gain != 51 || f.stops != 0 || time.Duration(f.epoch-when.Sub(f.start).Microseconds()).Abs() > 12000 {
		t.Error("payload, gain, timestamp or stale-stop isolation")
	}
	f.mu.Unlock()
	if got, ok := h.Level(pair.ID, "first"); !ok || got != 51 {
		t.Fatal(got, ok)
	}
	h.Stop(pair.ID, "first")
	if _, ok := h.Level(pair.ID, "first"); ok {
		t.Fatal("stopped stream remained available")
	}
	h.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("connection still open")
	}
	if h.List()[0].Online {
		t.Fatal("still online")
	}
	if err = h.Start(ctx, pair.ID, "first", when); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
}

func TestClockOutliers(t *testing.T) {
	now := time.Now()
	clock := []sample{{now, 300 * time.Microsecond, 99}, {now, 500 * time.Microsecond, 100}, {now, 600 * time.Microsecond, 101}, {now, 60 * time.Millisecond, 6000}, {now, 30 * time.Millisecond, -2000}}
	if got := estimate(clock, now.Add(time.Second)); got != 1_000_100 {
		t.Fatal(got)
	}
}
func TestPairFile(t *testing.T) {
	pair := Pair{ID: "out-mac", Name: "Mac", Kind: "mac", Secret: strings.Repeat("12", 32), Level: 21}
	dir := t.TempDir()
	p, _ := json.Marshal([]Pair{pair})
	if err := Install(dir, bytes.NewReader(p)); err != nil {
		t.Fatal(err)
	}
	if err := Install(dir, bytes.NewReader(p)); err == nil {
		t.Fatal("overwrote a pairing")
	}
	h, err := Open(dir)
	if err != nil || h.List()[0].Online {
		t.Fatal(err)
	}
	list, _ := json.Marshal(h.List())
	if bytes.Contains(list, []byte(pair.Secret)) {
		t.Fatal("pairing leak")
	}
	if _, e := New([]Pair{pair, pair}); e == nil {
		t.Fatal("duplicate room")
	}
	for _, id := range []string{"local", "group-1", "../out-z", "out-../x", "out-", "out-a,b"} {
		pair.ID = id
		if _, e := New([]Pair{pair}); e == nil {
			t.Fatal(id)
		}
	}
}
