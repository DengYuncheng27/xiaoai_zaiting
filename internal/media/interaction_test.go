package media

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/synctest"
	"time"
	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

type panelSpeaker struct {
	ignorePause bool
	testMi
	hub     *Hub
	panel   int
	onGuard *int
	fail    bool
	volume  int
	muted   *bool
	buffers int
}

func (m *panelSpeaker) PlayURL(_ context.Context, _, _, url string) error {
	m.calls = append(m.calls, "push")
	w := httptest.NewRecorder()
	m.hub.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
	if w.Code != 200 || w.Body.Len() == 0 {
		return errors.New("no audio")
	}
	m.buffers++
	m.status = xiaomi.PlayPlaying
	m.id = xiaomi.OurAudioID
	m.panel = xiaomi.PlayPlaying
	return nil
}
func (m *panelSpeaker) PlayStatus(context.Context, string) (xiaomi.PlayStatus, error) {
	return xiaomi.PlayStatus{Status: m.status, AudioID: m.id, Position: -1, Volume: m.volume}, nil
}
func (m *panelSpeaker) QuietReply(context.Context, string) func() (bool, error) {
	m.calls = append(m.calls, "quiet")
	return func() (bool, error) { m.calls = append(m.calls, "release"); return true, nil }
}
func (m *panelSpeaker) PanelMuted(context.Context, string) *bool { return m.muted }
func (m *panelSpeaker) PanelPlayback(context.Context, string) int {
	state := m.panel
	if m.onGuard != nil {
		m.panel = *m.onGuard
		m.onGuard = nil
	}
	return state
}
func (m *panelSpeaker) PlayerOp(ctx context.Context, id, action string) error {
	if action == "pause" && !m.ignorePause || action == "stop" {
		m.status = xiaomi.PlayPaused
	}
	return m.testMi.PlayerOp(ctx, id, action)
}
func (m *panelSpeaker) SetVolume(context.Context, string, int) error {
	m.calls = append(m.calls, "volume")
	return nil
}

func panelRoom(t *testing.T, model string) (*player.Room, *panelSpeaker) {
	t.Helper()
	mi := &panelSpeaker{hub: &Hub{}, volume: 35}
	s := New(mi, mi.hub, func(context.Context, player.Item) (string, error) {
		mi.calls = append(mi.calls, "resolve")
		if mi.fail {
			return "", online.ErrNoAudio
		}
		return "audio", nil
	}, "one", model)
	s.Binding = func(player.Item) int64 { return 1 }
	s.open = func(context.Context, string) (*Clip, error) {
		mi.calls = append(mi.calls, "validate")
		return clip(1000), nil
	}
	t.Cleanup(s.Release)
	room, err := player.Open(music.Demo{}, s, "")
	if err != nil {
		t.Fatal(err)
	}
	return room, mi
}
func requestVoice(t *testing.T, r *player.Room, q string) error {
	t.Helper()
	a, err := player.Interpret(q)
	if err != nil {
		t.Fatal(err)
	}
	return r.Voice(t.Context(), "one", a, 0)
}

func TestVoiceMasksOnlyLiveReplacementAndStopsAfterValidation(t *testing.T) {
	for _, model := range []string{"QH2P", "OH2P"} {
		t.Run(model, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, m := panelRoom(t, model)
				want := []string{"resolve", "validate", "pause", "stop", "push"}
				failed := []string{"resolve"}
				if model == "OH2P" {
					want = append(append([]string{"quiet"}, want...), "release")
					failed = []string{"quiet", "resolve", "release"}
				}
				for _, phrase := range []string{"播放我喜欢的音乐", "播放成都", "只播放泡沫"} {
					m.calls = nil
					if err := requestVoice(t, r, phrase); err != nil {
						t.Fatal(err)
					}
					if !slices.Equal(m.calls, want) {
						t.Fatal(phrase, m.calls)
					}
				}
				old := r.Status()
				m.calls = nil
				m.fail = true
				if !errors.Is(requestVoice(t, r, "播放晴天"), online.ErrNoAudio) || !slices.Equal(m.calls, failed) {
					t.Fatal("transport commands before validation", m.calls)
				}
				if st := r.Status(); !st.Playing || st.Current != old.Current || st.Revision != old.Revision {
					t.Fatal("queue changed", st)
				}
				m.calls = nil
				m.fail = false
				for _, phrase := range []string{"下一首放晴天", "顺序播放", "播完这首就停", "继续播放"} {
					if err := requestVoice(t, r, phrase); err != nil {
						t.Fatal(err)
					}
				}
				if len(m.calls) != 0 {
					t.Fatal("masked a non-playing command", m.calls)
				}
				if err := r.Do(t.Context(), "one", player.Action{Kind: "speak", Query: "播放稻香"}); err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(m.calls, []string{"resolve", "validate", "push"}) {
					t.Fatal("web search interrupted old stream", m.calls)
				}
			})
		})
	}
}

func TestVoiceOutputChecksMuteWithoutWritingIt(t *testing.T) {
	for _, scenario := range []string{"muted", "unmuted", "unknown", "zero"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, m := panelRoom(t, "qh2p")
				muted := scenario == "muted"
				if scenario != "unknown" {
					m.muted = &muted
				}
				if scenario == "zero" {
					m.volume = 0
				}
				if err := requestVoice(t, r, "放点歌呗"); err != nil {
					t.Fatal(err)
				}
				steps := r.Diagnostics("one", true)[0].Steps
				last := steps[len(steps)-1]
				if last.Label != "检查扬声器" || (last.State == "warn") != (muted || m.volume == 0) ||
					!slices.Equal(m.calls, []string{"resolve", "validate", "pause", "stop", "push"}) {
					t.Fatal(last, m.calls)
				}
			})
		})
	}
}

func TestScreenStatusCanOverrideStalePlaying(t *testing.T) {
	for _, scenario := range []string{"tap", "stopped", "late tap", "temporary", "unknown", "lost after tap", "previous screen", "foreign", "volume", "new lease"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, m := panelRoom(t, "QH2P")
				if err := requestVoice(t, r, "播放我喜欢的音乐"); err != nil {
					t.Fatal(err)
				}
				tick := func(d time.Duration) { time.Sleep(d); r.Tick(t.Context()) }
				if scenario == "previous screen" {
					m.panel = xiaomi.PlayPaused
				}
				tick(2400 * time.Millisecond)
				if scenario == "new lease" {
					if err := r.Do(t.Context(), "one", player.Action{Kind: "seek", Value: 5000}); err != nil {
						t.Fatal(err)
					}
				}
				if scenario == "late tap" {
					for range 9 {
						tick(2400 * time.Millisecond)
					}
				}
				start := r.Status()
				m.calls = nil
				m.panel = xiaomi.PlayPaused
				switch scenario {
				case "unknown":
					m.panel = -1
				case "stopped":
					m.panel = xiaomi.PlayStopped
				case "foreign":
					m.id = "other"
				case "volume":
					m.volume = 15
					r.SpeakerVolume(t.Context(), time.Now())
				}
				tick(2400 * time.Millisecond)
				frozen := r.Status().Position
				if scenario == "lost after tap" {
					m.panel = -1
					tick(2400 * time.Millisecond)
					m.panel = xiaomi.PlayPaused
				}
				if scenario == "temporary" {
					m.panel = xiaomi.PlayPlaying
				}
				tick(2400 * time.Millisecond)
				switch scenario {
				case "tap", "stopped", "late tap", "lost after tap", "foreign":
					tick(time.Minute)
					if st := r.Status(); st.Playing || st.Ended || st.Current != start.Current || st.Position != frozen || len(m.calls) != 0 {
						t.Fatal("queued music came back", m.calls, st)
					}
				case "volume":
					if st := r.Status(); !st.Playing || st.Volume != 15 || st.Current != start.Current || !slices.Equal(m.calls, []string{"push"}) || st.Position > frozen || frozen-st.Position > 27 {
						t.Fatal("volume recovery should reuse MP3 and position", m.calls, st, frozen)
					}
				default:
					if !r.Status().Playing || len(m.calls) != 0 {
						t.Fatal("unconfirmed pause won", r.Status(), m.calls)
					}
				}
			})
		})
	}
}

func TestFreshScreenReportBeforeAutomaticNext(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state int
	}{
		{"next", xiaomi.PlayPlaying}, {"tap", xiaomi.PlayPaused},
		{"stop", xiaomi.PlayStopped}, {"disconnected", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, m := panelRoom(t, "QH2P")
				if err := requestVoice(t, r, "播放我喜欢的音乐"); err != nil {
					t.Fatal(err)
				}
				time.Sleep(2 * time.Second)
				r.Tick(t.Context())
				first := r.Status()
				if first.Current.Song.DurationMS > 30000 {
					t.Fatal("did not measure the short test clip")
				}
				time.Sleep(time.Duration(first.Current.Song.DurationMS-first.Position) * time.Millisecond)
				r.Tick(t.Context())
				m.calls = nil
				// The first read says playing, the second is the last
				// check just before stopping the padded stream.
				m.onGuard = &tc.state
				time.Sleep(1200 * time.Millisecond)
				r.Tick(t.Context())
				st := r.Status()
				if tc.state == xiaomi.PlayPlaying {
					if !st.Playing || st.Current == first.Current || m.buffers != 2 {
						t.Fatal(st, m.calls)
					}
				} else if st.Playing || st.Ended || st.Current != first.Current || len(m.calls) != 0 || (st.Problem != "") != (tc.state < 0) {
					t.Fatal("advance without a fresh report", st, m.calls)
				}
			})
		})
	}
}

func TestUnpaddedScreenPauseAtSongBoundary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, m := panelRoom(t, "OH2P")
		if err := requestVoice(t, r, "播放我喜欢的音乐"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		r.Tick(t.Context())
		first := r.Status()
		time.Sleep(time.Duration(first.Current.Song.DurationMS-first.Position) * time.Millisecond)
		m.panel = xiaomi.PlayPaused
		r.Tick(t.Context())
		time.Sleep(3 * time.Second)
		r.Tick(t.Context())
		if st := r.Status(); st.Playing || st.Ended || st.Current != first.Current || m.buffers != 1 {
			t.Fatal(st, m.calls)
		}
	})
}
