package media

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

type pauseRelay struct {
	testMi
	samples []xiaomi.PlayStatus
}

func (m *pauseRelay) PlayStatus(context.Context, string) (xiaomi.PlayStatus, error) {
	if len(m.samples) == 0 {
		return xiaomi.PlayStatus{}, ErrMi
	}
	p := m.samples[0]
	m.samples = m.samples[1:]
	if p.Status < 0 {
		return p, ErrMi
	}
	return p, nil
}

func TestPauseRequiresFeedback(t *testing.T) {
	play := xiaomi.PlayStatus{Status: xiaomi.PlayPlaying, Position: -1}
	paused := xiaomi.PlayStatus{Status: xiaomi.PlayPaused}
	other := xiaomi.PlayStatus{Status: xiaomi.PlayPlaying, AudioID: "other"}
	missing := xiaomi.PlayStatus{Status: -1}
	for _, tc := range []struct {
		name    string
		reports []xiaomi.PlayStatus
		ops     []string
		want    error
	}{
		{"normal", []xiaomi.PlayStatus{play, paused}, []string{"pause"}, nil},
		{"late", []xiaomi.PlayStatus{play, play, paused}, []string{"pause"}, nil},
		{"ignored", []xiaomi.PlayStatus{play, play, play, paused}, []string{"pause", "stop"}, nil},
		{"still playing", []xiaomi.PlayStatus{play, play, play, play, play}, []string{"pause", "stop"}, errPauseUnconfirmed},
		{"changed source", []xiaomi.PlayStatus{play, play, other}, []string{"pause"}, ErrForeign},
		{"no lease", []xiaomi.PlayStatus{play, play, play}, []string{"pause"}, errPauseUnconfirmed},
		{"unknown", []xiaomi.PlayStatus{play, missing, play}, []string{"pause"}, errPauseUnconfirmed},
		{"missing first", []xiaomi.PlayStatus{missing, paused}, []string{"pause"}, nil},
		{"cancel", []xiaomi.PlayStatus{play}, nil, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				for _, model := range []string{"OH1P", "OH1M", "OH2P", "QH2P", "LX06", "L05B", "unknown"} {
					m := &pauseRelay{samples: tc.reports}
					s := New(m, &Hub{}, nil, "test", model)
					if tc.name != "no lease" {
						s.active = &Lease{}
					}
					ctx, cancel := context.WithCancel(t.Context())
					if tc.name == "cancel" {
						cancel()
					}
					err := s.Pause(ctx)
					cancel()
					if !errors.Is(err, tc.want) || !slices.Equal(m.calls, tc.ops) {
						t.Fatalf("%s: got %v, %v", model, m.calls, err)
					}
				}
			})
		})
	}
}

func TestWebPauseResumeAfterStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, m := panelRoom(t, "OH1P")
		m.ignorePause = true
		if err := r.Do(t.Context(), "one", player.Action{Kind: "start", Source: "daily"}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Second)
		before := r.Status()
		m.calls = nil
		if err := r.Do(t.Context(), "one", player.Action{Kind: "pause"}); err != nil {
			t.Fatal(err)
		}
		paused := r.Status()
		if !slices.Equal(m.calls, []string{"pause", "stop"}) || paused.Playing || paused.Position < before.Position || paused.Current != before.Current || paused.Next != before.Next {
			t.Fatal(m.calls, paused)
		}
		time.Sleep(3 * time.Second)
		if r.Status().Position != paused.Position {
			t.Fatal("position advanced while paused")
		}
		if err := r.Do(t.Context(), "one", player.Action{Kind: "resume"}); err != nil {
			t.Fatal(err)
		}
		if got := r.Status(); !got.Playing || got.Position < paused.Position-50 || got.Current != paused.Current || got.Next != paused.Next {
			t.Fatal(got)
		}
	})
}

func TestWebWarmResume(t *testing.T) {
	for _, scenario := range []string{"quick", "expired", "stop", "seek", "next"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, m := panelRoom(t, "QH2P")
				do := func(a player.Action) {
					t.Helper()
					if err := r.Do(t.Context(), "one", a); err != nil {
						t.Fatal(a.Kind, err)
					}
				}
				do(player.Action{Kind: "start", Source: "daily"})
				time.Sleep(3 * time.Second)
				r.Tick(t.Context()) // the padded stream can correct the catalog duration
				var old string
				for path := range m.hub.urls {
					old = path
				}
				start := time.Now()
				do(player.Action{Kind: "pause"})
				if old == "" || len(m.hub.urls) != 0 || time.Since(start) != 0 || r.Status().Playing {
					t.Fatal("slow pause or URL still active")
				}
				action := "resume"
				switch scenario {
				case "expired":
					time.Sleep(resumeWindow + time.Second)
				case "stop":
					do(player.Action{Kind: "stop"})
				case "seek":
					do(player.Action{Kind: "seek", Value: 8000})
				case "next":
					action = "next"
				}
				pos := r.Status().Position
				m.calls = nil
				start = time.Now()
				do(player.Action{Kind: action})
				if !r.Status().Playing || len(m.hub.urls) != 1 || m.hub.urls[old] != nil {
					t.Fatal("missing fresh URL")
				}
				if scenario == "quick" || scenario == "seek" {
					if !slices.Equal(m.calls, []string{"push"}) || time.Since(start) != 0 || r.Status().Position > pos || pos-r.Status().Position > 27 {
						t.Fatal("cold start or position lost", m.calls, pos, r.Status().Position)
					}
				} else if !slices.Equal(m.calls, []string{"resolve", "validate", "pause", "stop", "push"}) {
					t.Fatal(m.calls)
				}
			})
		})
	}
}

func TestPausedBufferIdentityAndExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, scenario := range []string{"owner", "song", "identity", "relink", "unlink", "expired", "resumed", "broken"} {
			s := New(nil, &Hub{}, nil, "one", "QH2P")
			c := clip(1000)
			closed := false
			c.cancel = func() { closed = true }
			it := player.Item{Owner: "one"}
			s.current = it
			s.binding = 7
			s.active = s.hub.Publish(c, 0)
			s.SuspendAt(0)
			binding := int64(7)
			switch scenario {
			case "song":
				it.Song.ID = "other"
			case "identity":
				it.LinkedMS = 99
			case "owner":
				it.Owner = "two"
			case "relink":
				binding++
			case "unlink":
				binding = 0
			case "expired":
				time.Sleep(resumeWindow + time.Second)
				synctest.Wait()
				if !closed {
					t.Fatal("timer retained clip")
				}
			case "broken":
				c.err = ErrDownload
			}
			got := s.takePaused(it, binding)
			time.Sleep(resumeWindow + time.Second)
			synctest.Wait()
			if scenario == "resumed" {
				if got != c || closed {
					t.Fatal("timer closed active clip")
				}
			} else if got != nil || !closed {
				t.Fatal(scenario, closed)
			}
		}
	})
}

type slowPanel struct{ pauseRelay }

func (m *slowPanel) PlayStatus(ctx context.Context, id string) (xiaomi.PlayStatus, error) {
	time.Sleep(200 * time.Millisecond)
	return m.pauseRelay.PlayStatus(ctx, id)
}
func (m *slowPanel) PanelPlayback(ctx context.Context, _ string) int {
	select {
	case <-ctx.Done():
		return -1
	case <-time.After(300 * time.Millisecond):
		return xiaomi.PlayPaused
	}
}
func TestPauseChecksPanelAndRelayTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, foreign := range []bool{false, true} {
			m := &slowPanel{}
			m.samples = []xiaomi.PlayStatus{{Status: xiaomi.PlayPlaying}, {Status: xiaomi.PlayPlaying}}
			if foreign {
				m.samples[1].AudioID = "other"
			}
			s := New(m, &Hub{}, nil, "one", "QH2P")
			s.active = &Lease{}
			s.panelPlaying = true
			start := time.Now()
			err := s.Pause(t.Context())
			if foreign && err != ErrForeign || !foreign && err != nil || time.Since(start) > 500*time.Millisecond {
				t.Fatal(err, time.Since(start))
			}
		}
	})
}

func TestPausedRetryGuards(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			p    xiaomi.PlayStatus
			want error
		}{
			{xiaomi.PlayStatus{Status: xiaomi.PlayPaused}, nil},
			{xiaomi.PlayStatus{Status: xiaomi.PlayPlaying}, ErrForeign},
			{xiaomi.PlayStatus{Status: xiaomi.PlayPaused, AudioID: "other"}, ErrForeign},
		} {
			m := &pauseRelay{samples: []xiaomi.PlayStatus{tc.p}}
			s := New(m, &Hub{}, nil, "one", "QH2P")
			err := s.retry(t.Context(), &Lease{Fetched: make(chan struct{})}, true)
			if err != tc.want || err != nil && len(m.calls) > 0 || err == nil && !slices.Equal(m.calls, []string{"pause", "stop", "push"}) {
				t.Fatal(err, m.calls)
			}
		}
	})
}
