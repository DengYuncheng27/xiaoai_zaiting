package player

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
)

type interactiveSpeaker struct {
	dummy
	offsets                            []int64
	releases, pauses, volumes, reports int
	pushErr, pauseErr                  error
}

func (d *interactiveSpeaker) Push(_ context.Context, it Item, ms int64, _ bool) (Delivery, error) {
	d.pushed = append(d.pushed, it.Song.ID)
	d.offsets = append(d.offsets, ms)
	if d.pushErr == nil {
		d.status = Feedback{Playing: true, Position: -1, Volume: d.status.Volume}
	}
	return Delivery{Offset: ms, Volume: d.status.Volume}, d.pushErr
}
func (d *interactiveSpeaker) Release()                          { d.releases++ }
func (d *interactiveSpeaker) Pause(context.Context) error       { d.pauses++; return d.pauseErr }
func (d *interactiveSpeaker) Volume(context.Context, int) error { d.volumes++; return nil }
func (d *interactiveSpeaker) Report(context.Context) (Feedback, error) {
	d.reports++
	return d.status, d.err
}

func speakerRoom(t *testing.T) (*Room, *interactiveSpeaker, *time.Time, func(time.Duration)) {
	t.Helper()
	r, now := demo(t)
	d := &interactiveSpeaker{}
	d.status = Feedback{Position: -1, Playing: true, Volume: 23}
	r.device = d
	say(t, r, "播放我喜欢的音乐")
	tick := func(elapsed time.Duration) { *now = now.Add(elapsed); r.Tick(t.Context()) }
	tick(30 * time.Second)
	return r, d, now, tick
}

func TestVolumeReplyRecovery(t *testing.T) {
	for _, scenario := range []string{"voice first", "pause first", "no position", "status stopped", "speaker resumes", "uninterrupted", "failed recovery"} {
		t.Run(scenario, func(t *testing.T) {
			r, d, now, tick := speakerRoom(t)
			voiceSong(t, r, "下一首放成都")
			before := r.Snapshot()
			prior := r.Recent("mei")
			d.status = Feedback{Paused: true, Position: 31235, Volume: 41}
			interrupted := *now
			wantMS := int64(31235)
			switch scenario {
			case "pause first":
				tick(2500 * time.Millisecond)
			case "no position", "status stopped":
				d.status.Position = -1
				d.status.Paused = scenario != "status stopped"
				wantMS = 30000
			case "failed recovery":
				d.pushErr = errors.New("speaker unavailable")
			case "uninterrupted":
				d.status.Playing = true
				d.status.Paused = false
			}
			r.SpeakerVolume(t.Context(), interrupted)
			tick(600 * time.Millisecond)
			if scenario == "speaker resumes" {
				d.status = Feedback{Playing: true, Volume: 41, Position: -1}
			}
			if scenario != "pause first" && scenario != "uninterrupted" && r.Status().Position != wantMS {
				t.Fatal("clock drifted during reply", r.Status())
			}
			for range 7 {
				tick(600 * time.Millisecond)
			}
			st := r.Status()
			if st.Ended || st.Volume != 41 || d.volumes != 0 || d.pauses != 0 || st.Revision != before.Revision ||
				!reflect.DeepEqual(before.Queue, r.Snapshot().Queue) || !reflect.DeepEqual(prior, r.Recent("mei")) {
				t.Fatal("recovery changed volume, queue or history", st, d)
			}
			if scenario == "uninterrupted" || scenario == "speaker resumes" {
				if len(d.pushed) != 1 || !st.Playing || d.releases != 0 {
					t.Fatal("restarted working playback", d, st)
				}
				return
			}
			if !slices.Equal(d.offsets, []int64{0, wantMS}) || d.pushed[0] != d.pushed[1] {
				t.Fatal("did not resume the right frame", d.offsets)
			}
			if scenario == "failed recovery" {
				if st.Playing || st.Problem == "" || st.Position != wantMS || d.releases != 1 {
					t.Fatal("failed recovery kept running", st, d)
				}
			} else if !st.Playing || st.Problem != "" || d.releases != 0 {
				t.Fatal("did not recover", st, d)
			}
			// The same voice request must not arm another push.
			d.status = Feedback{Paused: true, Position: -1, Volume: 41}
			tick(3 * time.Second)
			tick(3 * time.Second)
			if len(d.pushed) != 2 || r.Status().Playing {
				t.Fatal("recovery loop", d, r.Status())
			}
		})
	}
}

func TestWakeBeforeVolumeRecognition(t *testing.T) {
	for _, scenario := range []string{"wake", "late poll", "no command", "unchanged", "zero", "screen", "user pause", "expired", "foreign", "self resume"} {
		t.Run(scenario, func(t *testing.T) {
			r, d, now, tick := speakerRoom(t)
			d.status = Feedback{Padded: true, Position: -1, Volume: 23}
			tick(2400 * time.Millisecond)
			frozen := r.Status()
			at := now.Add(1720 * time.Millisecond)
			d.status.Volume = 13
			switch scenario {
			case "late poll", "no command":
				tick(2400 * time.Millisecond)
			case "unchanged":
				d.status.Volume = 23
			case "zero":
				d.status.Volume = 0
			case "screen":
				d.status.Paused, d.status.PanelPaused = true, true
			case "expired":
				at = now.Add(3100 * time.Millisecond)
			case "foreign":
				d.status.Foreign = true
			case "self resume":
				d.status.Playing = true
			}
			if received := at.Add(280 * time.Millisecond); now.Before(received) {
				*now = received
			}
			if scenario != "no command" {
				r.SpeakerVolume(t.Context(), at)
			}
			if scenario == "user pause" {
				say(t, r, "暂停")
			}
			for range 10 {
				tick(600 * time.Millisecond)
			}
			got := r.Status()
			resume := scenario == "wake" || scenario == "late poll"
			want := []int64{0}
			if resume {
				want = append(want, frozen.Position)
			}
			if !slices.Equal(d.offsets, want) || d.volumes != 0 || got.Current != frozen.Current ||
				got.Playing != (resume || scenario == "self resume") || resume && got.Volume != 13 {
				t.Fatal("unexpected recovery", d.offsets, got)
			}
		})
	}
}

func TestAdjustmentCannotResurrectPlayback(t *testing.T) {
	for _, scenario := range []string{"pause before", "pause after", "voice pause", "stop", "screen", "stale", "old track", "new track", "foreign", "offline", "cancelled", "declined"} {
		t.Run(scenario, func(t *testing.T) {
			r, d, now, tick := speakerRoom(t)
			at := *now
			d.status = Feedback{Paused: true, Position: -1, Volume: 42}
			ctx := t.Context()
			switch scenario {
			case "pause before":
				say(t, r, "暂停")
			case "screen":
				tick(2400 * time.Millisecond)
				tick(2400 * time.Millisecond)
				at = *now
			case "stale":
				at = now.Add(-6 * time.Second)
			case "old track":
				say(t, r, "下一首")
				d.status = Feedback{Paused: true, Position: -1, Volume: 42}
				at = now.Add(-time.Second)
			case "foreign":
				d.status.Foreign = true
			case "offline":
				d.err = errors.New("unavailable")
			case "cancelled":
				c, cancel := context.WithCancel(ctx)
				cancel()
				ctx = c
			case "declined":
				r.nativeUntil = now.Add(4 * time.Second)
			}
			r.SpeakerVolume(ctx, at)
			tick(600 * time.Millisecond)
			switch scenario {
			case "pause after":
				say(t, r, "暂停")
			case "voice pause":
				voiceSong(t, r, "暂停音乐")
			case "stop":
				voiceSong(t, r, "停止播放")
			case "new track":
				say(t, r, "换一首")
				d.status = Feedback{Paused: true, Position: -1, Volume: 42}
			}
			n := len(d.pushed)
			old := r.Status().Current
			for range 8 {
				tick(2400 * time.Millisecond)
			}
			st := r.Status()
			if len(d.pushed) != n || d.volumes != 0 || st.Playing || st.Ended || st.Current != old {
				t.Fatal("unexpected restart or track advance", d, st)
			}
			if scenario == "stop" && st.Position != 0 {
				t.Fatal("stop ignored")
			}
		})
	}
}

func TestVoiceResumeChecksScreenEvenBeforeNextPoll(t *testing.T) {
	r, d, _, _ := speakerRoom(t)
	d.status = Feedback{Paused: true, Position: 28900, Volume: 33}
	voiceSong(t, r, "接着播放")
	if !slices.Equal(d.offsets, []int64{0, 28900}) || !r.Status().Playing {
		t.Fatal("lost quick resume", d)
	}
	d.status = Feedback{Playing: true, Position: -1, Volume: 33}
	voiceSong(t, r, "继续")
	if len(d.pushed) != 2 {
		t.Fatal("restarted a playing song")
	}
}

func TestScreenPauseNeverReachesNextSong(t *testing.T) {
	for _, scenario := range []string{"mid song", "last second", "inside tail", "no frame duration", "paused at final check", "brief outage", "stop near tail", "stop crosses boundary", "single repeat"} {
		t.Run(scenario, func(t *testing.T) {
			r, d, _, tick := speakerRoom(t)
			if scenario == "single repeat" {
				say(t, r, "单曲循环")
			}
			first := r.Status()
			d.status = Feedback{Paused: true, Position: -1, Sent: true, Padded: true, AudioMS: first.Current.Song.DurationMS}
			elapsed := time.Duration(d.status.AudioMS-first.Position) * time.Millisecond
			switch scenario {
			case "mid song":
				elapsed = 4 * time.Second
			case "last second":
				elapsed -= 400 * time.Millisecond
			case "no frame duration":
				d.status.AudioMS = 0
			case "paused at final check":
				d.status.Playing = true
				d.status.Paused = false
				d.pauseErr = ErrAlreadyPaused
			case "stop near tail":
				d.status.Paused = false
			case "stop crosses boundary":
				d.status = Feedback{Position: -1}
				elapsed -= 4 * time.Second
			}
			tick(elapsed)
			position := r.Status().Position
			if scenario == "brief outage" {
				d.err = errors.New("lost status")
				tick(2400 * time.Millisecond)
				d.err = nil
			}
			tick(2500 * time.Millisecond)
			tick(10 * time.Minute)
			st := r.Status()
			if st.Playing || st.Ended || len(d.pushed) != 1 || st.Current != first.Current || st.Revision != first.Revision || st.Problem != "" || st.Position != position {
				t.Fatal("pause was mistaken for end", d, st)
			}
		})
	}
}

func TestOtherSpeechDuringPlayback(t *testing.T) {
	for _, phrase := range []string{"下一首放成都", "单曲循环", "播完这首就停"} {
		t.Run(phrase, func(t *testing.T) {
			r, d, _, tick := speakerRoom(t)
			d.status = Feedback{Paused: true, Position: 29500, Volume: 41}
			voiceSong(t, r, phrase)
			before := r.Snapshot()
			for range 3 {
				tick(600 * time.Millisecond)
			}
			if !slices.Equal(d.offsets, []int64{0, 29500}) || !reflect.DeepEqual(before.Queue, r.Snapshot().Queue) {
				t.Fatal(d.offsets, r.Status())
			}
		})
	}
}

func TestVolumeCannotRestartASharedClock(t *testing.T) {
	r, d, now, tick := speakerRoom(t)
	r.localClock = true
	before := r.Status()
	r.SpeakerVolume(t.Context(), *now)
	d.status = Feedback{Paused: true, Position: -1}
	tick(time.Second)
	d.status = Feedback{Playing: true, Position: 30000}
	tick(time.Second)
	if !r.Status().Playing || d.releases != 0 {
		t.Fatal("one missed sample stopped the sender")
	}
	d.status = Feedback{Paused: true, Position: -1}
	tick(6 * time.Minute)
	tick(time.Second)
	if st := r.Status(); st.Playing || st.Ended || st.Current != before.Current || d.releases != 1 || len(d.pushed) != 1 {
		t.Fatal("a speaker action advanced the shared queue", st)
	}
}
