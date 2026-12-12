package media

import (
	"context"
	"errors"
	"testing"

	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/player"
)

func TestSpeakerSourceFailureNeverSendsACommand(t *testing.T) {
	for _, model := range []string{"QH2P", "OH2P"} {
		for _, problem := range []error{online.ErrTrial, online.ErrRestricted, ErrDownload, ErrFormat} {
			t.Run(model+"-"+problem.Error(), func(t *testing.T) {
				mi := &testMi{}
				h := &Hub{}
				s := New(mi, h, func(context.Context, player.Item) (string, error) {
					if errors.Is(problem, online.ErrRestricted) || errors.Is(problem, online.ErrTrial) {
						return "", problem
					}
					return "test", nil
				}, "speaker", model)
				s.open = func(context.Context, string) (*Clip, error) { return nil, problem }
				defer s.Release()
				for _, playing := range []bool{false, true} {
					if playing {
						s.current = player.Item{Song: music.Sample(1), Owner: "home"}
						s.active = h.Publish(clip(1000), 0)
					}
					old := s.active
					d, err := s.Push(t.Context(), player.Item{Song: music.Sample(2), Owner: "home"}, 0, playing)
					if !errors.Is(err, problem) || !d.SourceFailed || d.Interrupted || len(mi.calls) != 0 || s.active != old {
						t.Fatal(d, err, mi.calls)
					}
				}
			})
		}
	}
}
