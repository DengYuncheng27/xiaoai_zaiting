package player

import (
	"errors"
	"testing"
	"time"
)

type groupDevice struct {
	dummy
	released int
}

func (d *groupDevice) Release() { d.released++ }

func TestSharedClock(t *testing.T) {
	for _, scenario := range []string{"advance", "finish", "lost", "recover"} {
		t.Run(scenario, func(t *testing.T) {
			seed, now := demo(t)
			say(t, seed, "播放我喜欢的音乐")
			d := &groupDevice{}
			group := Shared(seed.lib, d, seed.Snapshot())
			group.now = seed.now
			say(t, group, "继续播放")
			first := group.Status().Current
			step := func() {
				*now = now.Add(600 * time.Millisecond)
				group.Tick(t.Context())
			}
			switch scenario {
			case "advance", "finish":
				if scenario == "finish" {
					say(t, group, "播完这首就停")
				}
				d.status = Feedback{Finished: true}
				step()
				s := group.Status()
				if scenario == "advance" {
					if !s.Playing || s.Current == first || d.released != 0 || len(d.pushed) != 2 {
						t.Fatal("did not reuse sender", s)
					}
				} else if s.Playing || !s.Ended || d.released != 1 || len(d.pushed) != 1 {
					t.Fatal("failed to release after last track", s)
				}
			case "lost", "recover":
				d.err = errors.New("disconnected")
				step()
				step()
				if !group.Status().Playing || d.released != 0 {
					t.Fatal("premature disconnect")
				}
				if scenario == "recover" {
					d.err = nil
					d.status = Feedback{Playing: true, Position: 2100, Volume: 30}
				}
				step()
				s := group.Status()
				if scenario == "recover" {
					if !s.Playing || s.Position != 2100 || s.Volume != 30 || d.released != 0 {
						t.Fatal(s)
					}
				} else if s.Playing || s.Ended || s.Problem == "" || d.released != 1 {
					t.Fatal("sender still active after loss", s)
				}
			}
			if seed.Status().Current != first || len(seed.Snapshot().Queue.Next) == 0 {
				t.Fatal("shared queue modified source")
			}
		})
	}
}
