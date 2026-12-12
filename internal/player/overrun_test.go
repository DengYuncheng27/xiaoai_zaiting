package player

import (
	"errors"
	"testing"
	"time"
)

func atReportedEnd(t *testing.T) (*Room, *dummy, func(time.Duration)) {
	t.Helper()
	r, now := demo(t)
	d := &dummy{status: Feedback{Playing: true, Sent: true, Position: -1}}
	r.device = d
	say(t, r, "播放我喜欢的音乐")
	advance := func(elapsed time.Duration) {
		*now = now.Add(elapsed)
		r.Tick(t.Context())
	}
	advance(time.Duration(r.Status().Current.Song.DurationMS) * time.Millisecond)
	return r, d, advance
}

func TestStalePlayingEndFollowsMode(t *testing.T) {
	for _, mode := range []string{"顺序播放", "单曲循环", "播完这首就停"} {
		t.Run(mode, func(t *testing.T) {
			r, d, step := atReportedEnd(t)
			initial := r.Status().Current
			say(t, r, mode)
			step(3 * time.Second)
			step(3 * time.Second)
			step(3 * time.Second)
			if len(d.pushed) != 1 {
				t.Fatal("short overrun advanced playback")
			}
			step(3 * time.Second)
			st := r.Status()
			if mode == "播完这首就停" {
				if !st.Ended || st.Playing || len(d.pushed) != 1 {
					t.Fatal(st)
				}
				return
			}
			if !st.Playing || st.Position != 0 || len(d.pushed) != 2 || (st.Current == initial) != (mode == "单曲循环") {
				t.Fatal("automatic transition", st, d.pushed)
			}
			step(3 * time.Second)
			if len(d.pushed) != 2 {
				t.Fatal("duplicate handover")
			}
		})
	}
}

func TestEndRequiresReliableEvidence(t *testing.T) {
	for _, scenario := range []string{"partial", "foreign", "outage", "real progress", "suspend", "user pause", "seek"} {
		t.Run(scenario, func(t *testing.T) {
			r, d, step := atReportedEnd(t)
			step(3 * time.Second)
			switch scenario {
			case "partial":
				d.status.Sent = false
			case "foreign":
				d.status.Foreign = true
			case "outage":
				d.err = errors.New("no status")
			case "real progress":
				d.status.Position = 48000
			case "suspend":
				step(50 * time.Second)
			case "user pause":
				say(t, r, "暂停")
			case "seek":
				d.delivery.Offset = 22000
				if err := r.Do(t.Context(), "mei", Action{Kind: "seek", Value: 22000}); err != nil {
					t.Fatal(err)
				}
			}
			n := len(d.pushed)
			step(3 * time.Second)
			if scenario == "outage" {
				d.err = nil
			}
			step(3 * time.Second)
			if len(d.pushed) != n || r.Status().Ended {
				t.Fatal("advanced on unreliable evidence", r.Status())
			}
			if scenario == "partial" || scenario == "real progress" || scenario == "seek" {
				for range 6 {
					step(3 * time.Second)
				}
				if len(d.pushed) != n {
					t.Fatal("incorrect delayed transition")
				}
			}
		})
	}
}
