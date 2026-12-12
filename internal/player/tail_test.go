package player

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// Model a speaker which has buffered the entire song, reports no clock and
// would loop the same bytes if the room didn't silence it before moving on.
type loopingSpeaker struct {
	dummy
	pauses   int
	pauseErr error
}

func (s *loopingSpeaker) Pause(context.Context) error {
	s.pauses++
	return s.pauseErr
}

func playToTail(t *testing.T, mode string) (*Room, *loopingSpeaker, func(time.Duration)) {
	t.Helper()
	r, clock := demo(t)
	s := &loopingSpeaker{}
	r.device = s
	say(t, r, "播放我喜欢的音乐")
	if mode == "列表末尾" {
		st := r.Status()
		if err := r.Do(t.Context(), "mei", Action{Kind: "jump", Revision: st.Revision, Value: int64(st.Next - 1)}); err != nil {
			t.Fatal(err)
		}
		s.pushed = s.pushed[1:]
	} else {
		say(t, r, mode)
	}
	// The track is longer than its catalogue entry. The first poll must
	// adopt the measured duration without advancing to the next song.
	ms := r.Status().Current.Song.DurationMS + 3000
	s.status = Feedback{Playing: true, Position: -1, Sent: true, AudioMS: ms}
	tick := func(elapsed time.Duration) {
		*clock = clock.Add(elapsed)
		r.Tick(t.Context())
	}
	tick(time.Duration(ms-3000) * time.Millisecond)
	tick(2400 * time.Millisecond)
	if got := r.Status(); got.Current.Song.DurationMS != ms || got.Position != ms-600 || !got.Playing || len(s.pushed) != 1 || s.pauses != 0 {
		t.Fatalf("cut off the original ending: %+v", got)
	}
	return r, s, tick
}

func TestBufferedSpeakerHandoff(t *testing.T) {
	for _, mode := range []string{"顺序播放", "列表循环", "单曲循环", "随机播放", "播完这首就停", "列表末尾"} {
		t.Run(mode, func(t *testing.T) {
			r, s, tick := playToTail(t, mode)
			first := r.Status().Current
			tick(600 * time.Millisecond)
			if s.pauses != 0 || len(s.pushed) != 1 {
				t.Fatal("no room for speaker startup latency")
			}
			tick(600 * time.Millisecond)
			tick(600 * time.Millisecond)
			st := r.Status()
			if s.pauses != 1 {
				t.Fatalf("old stream was not paused at the tail: %d", s.pauses)
			}
			if mode == "播完这首就停" || mode == "列表末尾" {
				if !st.Ended || st.Playing || len(s.pushed) != 1 {
					t.Fatal(st)
				}
				return
			}
			if !st.Playing || len(s.pushed) != 2 || (st.Current == first) != (mode == "单曲循环") {
				t.Fatal(st, s.pushed)
			}
			run := r.Diagnostics("mei", false)[0]
			if run.Origin != "自动续播" || run.State != "ok" || !strings.Contains(run.Steps[1].Detail, "静音") {
				t.Fatal(run)
			}
			tick(2400 * time.Millisecond)
			if len(s.pushed) != 2 || s.pauses != 1 {
				t.Fatal("duplicate handover")
			}
		})
	}
}

func TestSpeakerPauseJustBeforeTail(t *testing.T) {
	r, clock := demo(t)
	s := &loopingSpeaker{}
	r.device = s
	say(t, r, "播放我喜欢的音乐")
	d := r.Status().Current.Song.DurationMS
	s.status = Feedback{Paused: true, Position: -1, Sent: true, AudioMS: d}
	*clock = clock.Add(time.Duration(d-700) * time.Millisecond)
	r.Tick(t.Context())
	*clock = clock.Add(2400 * time.Millisecond)
	r.Tick(t.Context())
	if st := r.Status(); st.Ended || st.Playing || len(s.pushed) != 1 || s.pauses != 0 {
		t.Fatal("physical pause advanced the queue", st)
	}
}

func TestBufferedSpeakerNeedsFreshEvidence(t *testing.T) {
	for _, scenario := range []string{"real progress", "partial", "outage", "suspend", "foreign", "manual pause", "seek", "pause failed", "unmeasured"} {
		t.Run(scenario, func(t *testing.T) {
			r, s, tick := playToTail(t, "顺序播放")
			elapsed := 2400 * time.Millisecond
			switch scenario {
			case "real progress":
				s.status.Position = 44000
			case "partial":
				s.status.Sent = false
			case "outage":
				s.err = errors.New("disconnected")
			case "suspend":
				elapsed = 40 * time.Second
			case "foreign":
				s.status.Foreign = true
			case "manual pause":
				say(t, r, "暂停")
			case "seek":
				s.delivery.Offset = 24000
				if err := r.Do(t.Context(), "mei", Action{Kind: "seek", Value: 24000}); err != nil {
					t.Fatal(err)
				}
			case "pause failed":
				s.pauseErr = errors.New("pause failed")
			case "unmeasured":
				s.status.AudioMS = 0
			}
			n, pauses := len(s.pushed), s.pauses
			tick(elapsed)
			if scenario == "pause failed" {
				if s.pauses != 1 || r.Status().Problem == "" || r.Status().Playing {
					t.Fatal(r.Status(), s.pauses)
				}
			} else if s.pauses != pauses {
				t.Fatal("unwanted pause")
			}
			if len(s.pushed) != n || r.Status().Ended {
				t.Fatal("unwanted advance", r.Status())
			}
		})
	}
}
