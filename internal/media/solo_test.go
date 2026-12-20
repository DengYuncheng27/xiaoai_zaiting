package media

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"zaiting/internal/music"
	"zaiting/internal/player"
)

// Seed only the first delivery with a silent clip. Subsequent commands
// take the same room and transport paths as an ordinary web request.
type soloTrial struct{ *Solo }

func (d *soloTrial) Push(ctx context.Context, it player.Item, ms int64, replace bool) (player.Delivery, error) {
	if d.stream != "" {
		return d.Solo.Push(ctx, it, ms, replace)
	}
	result, err := d.send(ctx, clip(1000), ms)
	if err == nil {
		d.item = it
		d.login = d.binding(it)
	}
	return result, err
}

func TestLocalSolo(t *testing.T) {
	for _, scenario := range []string{"resume", "lost at pause", "expired", "seek", "other account", "stop", "next"} {
		t.Run(scenario, func(t *testing.T) {
			var mu sync.Mutex
			var calls []string
			var active string
			paused := false
			token := strings.Repeat("k", 40)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.Header.Get("Authorization") != "Bearer "+token || !strings.HasPrefix(r.URL.Path, "/v1/solo/") {
					t.Error("wrong transport")
				}
				cmd := strings.TrimPrefix(r.URL.Path, "/v1/solo/")
				key := r.Header.Get("X-Stream")
				if cmd == "devices" {
					return
				}
				calls = append(calls, cmd)
				if cmd == "play" {
					if len(key) != 32 || r.Header.Get("X-Members") != "only" {
						t.Error("unscoped")
					}
					_, _ = io.Copy(io.Discard, r.Body)
					active = key
				} else if key != active || active == "" {
					t.Error("wrong stream")
				}
				switch cmd {
				case "pause":
					if scenario == "lost at pause" {
						w.WriteHeader(404)
						return
					}
					paused = true
				case "resume":
					if scenario == "expired" {
						w.WriteHeader(404)
						return
					}
					paused = false
				}
				_ = json.NewEncoder(w).Encode(castState{Elapsed: 1450, Paused: paused, Frames: map[string]uint64{"only": 78}, Levels: map[string]int{"only": 20}})
			}))
			defer srv.Close()
			b, err := NewMiPlay(srv.URL, token)
			if err != nil {
				t.Fatal(err)
			}
			login := int64(81)
			cold := errors.New("cold")
			d := &soloTrial{b.Solo("only", func(context.Context, player.Item) (string, error) { return "", cold }, func(player.Item) int64 { return login }, nil)}
			room, err := player.OpenOutput(music.Demo{}, d, "")
			if err != nil {
				t.Fatal(err)
			}
			do := func(a player.Action) error { return room.Do(t.Context(), "user", a) }
			if err = do(player.Action{Kind: "start", Source: "daily"}); err != nil {
				t.Fatal(err)
			}
			before := room.Status()
			if err = do(player.Action{Kind: "pause"}); err != nil || room.Status().Playing {
				t.Fatal(err)
			}
			if scenario == "lost at pause" {
				if d.stream != "" || d.held || room.Status().Current != before.Current {
					t.Fatal("lost stream remained live")
				}
				return
			}
			action := player.Action{Kind: "resume"}
			switch scenario {
			case "seek":
				if err = do(player.Action{Kind: "seek", Value: 3000}); err != nil {
					t.Fatal(err)
				}
			case "stop":
				action.Kind = "stop"
			case "next":
				action.Kind = "next"
			case "other account":
				login++
			}
			err = do(action)
			mu.Lock()
			defer mu.Unlock()
			switch scenario {
			case "resume":
				st := room.Status()
				if err != nil || !st.Playing || st.Position < 1450 || st.Current != before.Current || st.Revision != before.Revision || !slices.Equal(calls, []string{"play", "pause", "resume"}) {
					t.Fatal(err, st, calls)
				}
			case "stop":
				if err != nil || d.stream != "" || !slices.Equal(calls, []string{"play", "pause", "stop"}) {
					t.Fatal(err, calls)
				}
			default:
				if !errors.Is(err, cold) || room.Status().Playing || slices.Contains(calls, "resume") != (scenario == "expired") {
					t.Fatal(err, calls)
				}
			}
		})
	}
}

func TestSoloRouting(t *testing.T) {
	for _, route := range []string{"LAN", "other room", "legacy", "unreachable", "rejected", "lost reply", "group conflict", "cancelled"} {
		t.Run(route, func(t *testing.T) {
			var probes, plays atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				cmd := strings.TrimPrefix(r.URL.Path, "/v1/solo/")
				switch cmd {
				case "ready":
					probes.Add(1)
					if route == "legacy" {
						w.WriteHeader(400)
						return
					}
					if route == "unreachable" {
						<-r.Context().Done()
						return
					}
					ids := []string{"other"}
					if route != "other room" {
						ids = append(ids, "one")
					}
					_ = json.NewEncoder(w).Encode(castState{Devices: ids})
					return
				case "play":
					plays.Add(1)
					_, _ = io.Copy(io.Discard, r.Body)
					switch route {
					case "lost reply":
						w.WriteHeader(500)
						return
					case "rejected":
						w.WriteHeader(424)
						return
					case "group conflict":
						w.WriteHeader(409)
						return
					}
				}
				_ = json.NewEncoder(w).Encode(castState{Frames: map[string]uint64{"one": 1}, Levels: map[string]int{"one": 20}, Paused: cmd == "pause"})
			}))
			defer srv.Close()
			b, err := NewMiPlay(srv.URL, strings.Repeat("t", 36))
			if err != nil {
				t.Fatal(err)
			}
			h := &Hub{}
			mi := &cachedSpeaker{hub: h}
			opened, resolved := 0, 0
			resolve := func(context.Context, player.Item) (string, error) { resolved++; return "", nil }
			speaker := New(mi, h, resolve, "one", "OH1P")
			speaker.open = func(context.Context, string) (*Clip, error) { opened++; return clip(150), nil }
			speaker.Binding = func(player.Item) int64 { return 42 }
			s := b.Solo("one", resolve, speaker.Binding, speaker)
			defer s.Release()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			if route == "cancelled" {
				cancel()
			}
			it := player.Item{Song: music.Song{ID: "one"}}
			d, err := s.Push(ctx, it, 0, false)
			if route == "cancelled" {
				if err == nil || opened != 0 || len(mi.calls) > 0 || plays.Load() != 0 {
					t.Fatal("cancelled request delivered")
				}
				return
			}
			if opened != 1 || resolved != 1 || probes.Load() != 1 {
				t.Fatal("repeated audio fetch or probe", opened, resolved, probes.Load())
			}
			switch route {
			case "lost reply", "group conflict":
				if err == nil || d.Interrupted != (route == "lost reply") || len(mi.calls) > 0 || len(mi.streams) > 0 {
					t.Fatal("unsafe fallback", err, d)
				}
			case "LAN":
				if err != nil || !s.LocalClock() || plays.Load() != 1 || len(mi.calls) > 0 {
					t.Fatal("not local", err)
				}
				if err = s.Pause(ctx); err != nil {
					t.Fatal(err)
				}
				s.SuspendAt(100)
				if _, err = s.Push(ctx, it, 100, false); err != nil || probes.Load() != 1 || opened != 1 || len(mi.calls) > 0 {
					t.Fatal("cold resume", err)
				}
			default:
				if err != nil || s.LocalClock() || len(mi.streams) != 1 || (plays.Load() == 1) != (route == "rejected") {
					t.Fatal("native route", err, plays.Load())
				}
				if report, err := s.Report(ctx); err != nil || !report.Playing {
					t.Fatal("wrong report source", err)
				}
			}
		})
	}
}

func TestSoloReplaceSession(t *testing.T) {
	for _, tc := range []struct {
		name       string
		play, stop int
		fallback   bool
	}{
		{"expired", 424, 404, true},
		{"still paused", 424, 200, true},
		{"stop unconfirmed", 424, 500, false},
		{"group conflict", 409, 0, false},
		{"lost reply", 500, 0, false},
		{"healthy", 200, 0, false},
		{"playing", 424, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const old = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			var stops atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/solo/play":
					_, _ = io.Copy(io.Discard, r.Body)
					w.WriteHeader(tc.play)
				case "/v1/solo/stop":
					if r.Header.Get("X-Stream") == old {
						stops.Add(1)
						if tc.stop == 0 {
							t.Error("unexpected stop of paused session")
							return
						}
						w.WriteHeader(tc.stop)
					}
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				_ = json.NewEncoder(w).Encode(castState{Frames: map[string]uint64{"one": 1}, Levels: map[string]int{"one": 20}})
			}))
			defer srv.Close()
			b, err := NewMiPlay(srv.URL, strings.Repeat("t", 36))
			if err != nil {
				t.Fatal(err)
			}
			h := &Hub{}
			mi := &cachedSpeaker{hub: h}
			opened, resolved := 0, 0
			resolve := func(context.Context, player.Item) (string, error) { resolved++; return "", nil }
			speaker := New(mi, h, resolve, "one", "OH1P")
			speaker.open = func(context.Context, string) (*Clip, error) { opened++; return clip(150), nil }
			speaker.Binding = func(player.Item) int64 { return 42 }
			s := b.Solo("one", resolve, speaker.Binding, speaker)
			s.stream = old
			if tc.name != "playing" {
				s.SuspendAt(100)
			}
			_, err = s.Push(t.Context(), player.Item{Song: music.Song{ID: "new"}}, 0, false)
			if (err == nil) != (tc.fallback || tc.play == 200) || s.usingNative != tc.fallback || (len(mi.streams) == 1) != tc.fallback || len(mi.streams) > 1 {
				t.Fatal(err, s.usingNative, len(mi.streams))
			}
			if opened != 1 || resolved != 1 || stops.Load() > 1 || (stops.Load() == 1) != (tc.stop != 0) {
				t.Fatal("unexpected fetch or stop count", opened, resolved, stops.Load())
			}
			if tc.fallback && (s.held || s.stream != "") {
				t.Fatal("stale session retained")
			}
			if err != nil && (s.held != (tc.name != "playing") || s.stream != old) {
				t.Fatal("lost original session")
			}
			if err == nil {
				s.Release()
			}
		})
	}
}
