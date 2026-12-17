package player

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

type blockedPoll struct {
	*interactiveSpeaker
	entered chan struct{}
}

func (d *blockedPoll) Report(ctx context.Context) (Feedback, error) {
	close(d.entered)
	select {
	case <-ctx.Done():
		return Feedback{}, ctx.Err()
	case <-time.After(5 * time.Second):
		return Feedback{}, context.DeadlineExceeded
	}
}
func TestPausePreemptsPoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, d, now, _ := speakerRoom(t)
		slow := &blockedPoll{d, make(chan struct{})}
		r.device = slow
		*now = now.Add(3 * time.Second)
		go r.Tick(t.Context())
		<-slow.entered
		start := time.Now()
		if err := r.Do(t.Context(), "mei", Action{Kind: "pause"}); err != nil {
			t.Fatal(err)
		}
		if r.Status().Playing || d.pauses != 1 || r.missed != 0 || time.Since(start) != 0 {
			t.Fatal("blocked by poll", d.pauses, r.missed, time.Since(start))
		}
	})
}
