package media

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"zaiting/internal/player"
)

func TestMiPlayDiscoveryErrors(t *testing.T) {
	for _, status := range []int{403, 503} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "sensitive sender response", status)
		}))
		sender, err := NewMiPlay(srv.URL, strings.Repeat("k", 40))
		if err != nil {
			t.Fatal(err)
		}
		_, err = sender.Devices(t.Context())
		srv.Close()
		if err == nil || err == ErrBridge || strings.Contains(err.Error(), "sensitive") || (err == ErrDiscovery) != (status == 503) {
			t.Fatal("unexpected discovery error", status, err)
		}
	}
}

func TestCastReceiver(t *testing.T) {
	ctx := t.Context()
	token := strings.Repeat("m", 40)
	var mu sync.Mutex
	var active string
	stops, plays := 0, 0
	c := clip(600)
	off, pos, _ := c.Position(ctx, 2000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Cookie") != "" {
			t.Error("credentials")
		}
		key := r.Header.Get("X-Stream")
		switch r.URL.Path {
		case "/v1/devices":
			fmt.Fprint(w, `{"devices":["a","b"]}`)
			return
		case "/v1/play":
			if len(key) != 32 || key == active || r.Header.Get("X-Members") != "a,b" {
				t.Error("invalid play headers")
			}
			active = key
			plays++
			b, err := io.ReadAll(r.Body)
			if err != nil || int64(len(b)) != int64(len(c.data))-off || int64(len(b)) != r.ContentLength {
				t.Error("wrong offset")
			}
		case "/v1/status":
			if key != active {
				t.Error("wrong status key")
			}
		case "/v1/volume":
			if key != active || r.Header.Get("X-Member") != "b" || r.Header.Get("X-Volume") != "28" {
				t.Error("bad level request")
			}
		case "/v1/stop":
			if key != active {
				t.Error("wrong stop key")
			}
			stops++
			active = ""
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(castState{Elapsed: 1530, Levels: map[string]int{"a": 14, "b": 28, "unknown": 99}, Frames: map[string]uint64{"a": 72, "b": 72}, Done: r.URL.Path == "/v1/status"})
	}))
	defer srv.Close()
	bridge, err := NewMiPlay(srv.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	if devices, err := bridge.Devices(ctx); err != nil || len(devices) != 2 {
		t.Fatal(devices, err)
	}
	g := bridge.Group([]string{"a", "b"}, nil)
	for range 2 {
		d, err := g.send(ctx, c, 2000)
		if err != nil || d.Volume != 21 || d.Offset != pos {
			t.Fatal(d, err)
		}
	}
	if e := g.MemberVolume(ctx, "foreign", 28); e == nil {
		t.Fatal("out-of-group volume")
	}
	if e := g.MemberVolume(ctx, "b", 28); e != nil {
		t.Fatal(e)
	}
	report, err := g.Report(ctx)
	if err != nil || report.Position != pos+1530 || report.Playing || !report.Finished || len(g.Levels()) != 2 {
		t.Fatal(report, err)
	}
	if err = g.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	g.Release()
	mu.Lock()
	defer mu.Unlock()
	if plays != 2 || stops != 1 || active != "" {
		t.Fatalf("plays %d stops %d", plays, stops)
	}
}

func TestChangeMembersKeepsStreamAndHandlesLostResponse(t *testing.T) {
	ctx := t.Context()
	var mu sync.Mutex
	var calls []string
	active := []string{"a", "b"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("X-Stream") != "current" {
			t.Error("wrong live stream")
		}
		ids := r.Header.Get("X-Members")
		calls = append(calls, r.Method+" "+r.URL.Path+" "+ids)
		switch r.URL.Path {
		case "/v1/members":
			if r.ContentLength != 0 {
				t.Error("uploaded audio again")
			}
			switch ids {
			case "a":
				active = []string{"a"}
			case "a,c":
				w.WriteHeader(502)
				return
			case "b,a":
				active = []string{"a", "b"}
				// No JSON reply. The final state can be read back by key.
				return
			default:
				t.Error("unexpected members", ids)
			}
		case "/v1/status":
		default:
			t.Error("membership edit used a playback command", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(castState{Members: active, Levels: map[string]int{"a": 19, "b": 40}, Frames: map[string]uint64{"a": 123, "b": 5}, Elapsed: 4567})
	}))
	defer srv.Close()
	b, _ := NewMiPlay(srv.URL, strings.Repeat("z", 40))
	g := b.Group([]string{"a", "b"}, nil)
	g.stream = "current"
	g.offset = 8765
	if err := g.ChangeMembers(ctx, []string{"a"}); err != nil || !reflect.DeepEqual(g.Levels(), map[string]int{"a": 19}) {
		t.Fatal(err, "wrong levels", g.Levels())
	}
	if err := g.MemberVolume(ctx, "b", 11); err == nil {
		t.Fatal("volume reached a removed speaker")
	}
	if err := g.ChangeMembers(ctx, []string{"a", "c"}); err != ErrConnect || !reflect.DeepEqual(g.members, []string{"a"}) {
		t.Fatal("failed join changed group", err)
	}
	if err := g.ChangeMembers(ctx, []string{"b", "a"}); err != nil || len(g.Levels()) != 2 {
		t.Fatal("lost response not reconciled", err)
	}
	if g.stream != "current" || g.offset != 8765 {
		t.Fatal("restarted stream")
	}
	for _, ids := range [][]string{nil, {}, {"a", "a"}, {"a,b"}, {""}} {
		if err := g.ChangeMembers(ctx, ids); err == nil {
			t.Fatal("bad members", ids)
		}
	}
	g.stream = ""
	if err := g.ChangeMembers(ctx, []string{"b"}); err != nil || len(g.Levels()) != 1 {
		t.Fatal("paused edit", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(calls, []string{"POST /v1/members a", "POST /v1/members a,c", "GET /v1/status ", "POST /v1/members b,a", "GET /v1/status "}) {
		t.Fatal(calls)
	}
}

func TestCastSourceFailureBeforeSender(t *testing.T) {
	b, err := NewMiPlay("http://127.0.0.1", strings.Repeat("s", 32))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"123", "qq:song1"} {
		g := b.Group([]string{"a", "b"}, func(_ context.Context, it player.Item) (string, error) {
			if it.Song.ID != id {
				t.Fatal("lost provider identity")
			}
			return "https://untrusted.invalid/file.mp3", nil
		})
		var track player.Item
		track.Song.ID = id
		d, e := g.Push(t.Context(), track, 0, true)
		if e != ErrDownload || !d.SourceFailed || d.Interrupted || g.stream != "" {
			t.Fatal("invalid media incorrectly took over", d, e)
		}
	}
}

func TestCastBounds(t *testing.T) {
	token := strings.Repeat("x", 32)
	for _, bad := range []string{"http://example.org", "http://127.0.0.1:88/../", "http://x@localhost", "http://localhost?q=x", "https://localhost", "wrong"} {
		if _, err := NewMiPlay(bad, token); err == nil {
			t.Error("allowed", bad)
		}
	}
	if _, err := NewMiPlay("http://localhost", "short"); err == nil {
		t.Fatal("empty or short token")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/stop" {
			fmt.Fprint(w, "{}")
			return
		}
		fmt.Fprint(w, `{"levels":{"a":13}}`)
	}))
	defer srv.Close()
	b, _ := NewMiPlay(srv.URL, token)
	g := b.Group([]string{"a", "b"}, nil)
	if d, err := g.send(t.Context(), clip(30), 0); err != ErrConnect || !d.Interrupted {
		t.Fatal("partial start declared success", err)
	}
}
