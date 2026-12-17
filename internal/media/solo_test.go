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
	"testing"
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
