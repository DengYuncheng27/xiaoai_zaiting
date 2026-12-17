package player

import (
	"context"
	"errors"
	"time"

	"zaiting/internal/diagnostic"
)

// The last status check inside PauseAtEnd can catch a tap after the poll that
// appeared to end a track. In that case there is no automatic next song.
var ErrAlreadyPaused = errors.New("音箱已经暂停")

func (r *Room) pauseAtEnd(ctx context.Context) error {
	if d, ok := r.device.(interface{ PauseAtEnd(context.Context) error }); ok {
		return d.PauseAtEnd(ctx)
	}
	return r.device.Pause(ctx)
}

const (
	replyWindow = 5 * time.Second
	replyWait   = 1800 * time.Millisecond
	replyLead   = 1500 * time.Millisecond
	volumeLead  = 3 * time.Second
)

// SpeakerVolume records only the timing of a native volume adjustment. It
// cannot start a paused room or apply the same relative adjustment twice.
func (r *Room) SpeakerVolume(ctx context.Context, at time.Time) {
	r.op.Lock()
	defer r.op.Unlock()
	if ctx.Err() == nil {
		r.expectReply(at, volumeLead)
	}
}

func (r *Room) expectReply(at time.Time, lead time.Duration) {
	now := r.now()
	if r.device == nil || r.localClock || r.since.IsZero() || at.Before(r.startedAt) ||
		now.Sub(at) > replyWindow || now.Before(r.nativeUntil) {
		return
	}
	// A pause already observed well before the utterance belongs to the user.
	if !r.quietAt.IsZero() && at.Sub(r.quietAt) > lead {
		return
	}
	if at.After(now) {
		at = now
	}
	r.replyAt = at
}

// The speaker may resume on its own. While waiting, neither the web clock
// nor the decision about the end of the track may advance through silence.
func (r *Room) freeze(f Feedback, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.quietAt.IsZero() {
		at := now
		if !r.replyAt.IsZero() && r.replyAt.Before(at) {
			at = r.replyAt
		}
		r.snap.Position = r.positionAt(at)
		r.quietVolume = r.snap.Volume
		r.quietAt = now
	}
	d := r.snap.Queue.Current.Song.DurationMS
	// Several speakers send zero in place of a missing elapsed time.
	if f.Paused && f.Position > 0 && (d <= 0 || f.Position < d) {
		r.snap.Position = f.Position
	}
	if f.Volume >= 0 {
		r.snap.Volume = f.Volume
	}
	r.tailAt = time.Time{}
	r.endSince = time.Time{}
}

func (r *Room) sounding(now time.Time) {
	if !r.quietAt.IsZero() {
		r.mu.Lock()
		r.since = now
		r.quietAt = time.Time{}
		r.mu.Unlock()
		r.replyAt = time.Time{}
	} else if now.Sub(r.replyAt) >= replyWait {
		r.replyAt = time.Time{}
	}
}

// Called after checking ownership, under op. Only an interruption closely
// associated with a command which should preserve playback gets one retry.
func (r *Room) interrupted(ctx context.Context, f Feedback, now time.Time) bool {
	if f.Playing && !f.Paused {
		r.sounding(now)
		return false
	}
	if now.Sub(r.replyAt) > replyWindow {
		r.replyAt = time.Time{}
	}
	if !r.localClock && r.quietAt.IsZero() && r.replyAt.IsZero() {
		st := r.Status()
		d := st.Current.Song.DurationMS
		// Legacy, unpadded streams can report pause without timing at
		// natural EOF. On padded streams those same bytes are still music.
		if !f.Padded && !f.PanelPaused && f.AudioMS == 0 && d > 0 &&
			(!f.Paused && st.Position >= d-3500 || f.Paused && f.Position < 0 && st.Position >= d-250) {
			return false
		}
	}
	first := r.quietAt.IsZero()
	r.freeze(f, now)
	if first {
		return true
	}
	// Xiao AI may stop the stream on wake, well before recognition. If the
	// level has changed, allow one more conversation poll to catch up. A
	// level change alone never authorizes a resume.
	changed := r.quietVolume >= 0 && f.Volume > 0 && f.Volume != r.quietVolume
	if r.replyAt.IsZero() && changed && !r.localClock && !f.Paused && !f.PanelPaused && now.Sub(r.quietAt) < volumeLead {
		return true
	}
	if !r.replyAt.IsZero() && now.Sub(r.replyAt) < replyWait {
		return true
	}
	// Only a volume command can have this longer lead. Require independent
	// evidence before associating it with an earlier interruption.
	if r.replyAt.Sub(r.quietAt) > replyLead && (!changed || f.PanelPaused) {
		r.replyAt = time.Time{}
	}
	if !r.replyAt.IsZero() {
		s := r.Status()
		r.working("resume")
		c := r.startTrace(ctx, s.Current.Owner, "小爱语音", Action{Kind: "resume"})
		diagnostic.Start(c, "output", "恢复原曲", "小爱操作后仍处于暂停，沿用当前进度和音量")
		err := r.continueHere(c)
		diagnostic.End(c, Message(err))
		r.complete(err)
		return true
	}
	r.device.Release()
	r.put(r.Snapshot(), false)
	return true
}

func (r *Room) checkResume(ctx context.Context) error {
	f, err := r.device.Report(ctx)
	if err != nil {
		return err
	}
	if f.Foreign || f.Finished {
		return errors.New("音箱已切换内容，请确认当前播放")
	}
	if f.Playing && !f.Paused {
		r.sounding(r.now())
		return nil
	}
	r.freeze(f, r.now())
	return r.continueHere(ctx)
}

func (r *Room) continueHere(ctx context.Context) error {
	s := r.Snapshot()
	// A clock capped inside the silent tail has no MP3 frame at EOF.
	// Start inside the last second instead of replaying the entire song.
	if d := s.Queue.Current.Song.DurationMS; d > 0 && s.Position >= d {
		s.Position = max(0, d-1000)
	}
	r.replyAt = time.Time{}
	c, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	// Keep the active clip for a frame-aligned push. No fallback, new
	// history entry, queue change, or second write of the volume.
	err := r.play(c, s, true, Action{Kind: "resume"}, false)
	if err != nil && !r.since.IsZero() {
		r.device.Release()
		r.put(s, false)
	}
	return err
}
