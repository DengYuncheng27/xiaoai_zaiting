package player

import (
	"context"
	"errors"
	"time"
	"zaiting/internal/diagnostic"
	"zaiting/internal/music"
)

// AudioMS is available only after sending all the original frames of a
// padded stream. Give the decoder a second to start, then check again inside
// the silent tail. A fresh report is mandatory even when the clock is due.
func (r *Room) inSilentTail(f Feedback) bool {
	if !f.Sent || f.AudioMS <= 0 || !f.Playing || f.Paused || f.Foreign {
		r.tailAt = time.Time{}
		return false
	}
	r.mu.Lock()
	r.snap.Queue.Current.Song.DurationMS = f.AudioMS
	at := r.since.Add(time.Duration(f.AudioMS-r.snap.Position)*time.Millisecond + time.Second)
	r.mu.Unlock()
	if f.Position >= 0 && f.Position < f.AudioMS {
		r.tailAt = time.Time{}
		return false
	}
	ready := !r.tailAt.IsZero() && !r.now().Before(at)
	r.tailAt = at
	return ready
}

// A few firmwares keep returning "playing" after a stream ends. Require
// both a fully sent stream and healthy, consecutive reports at the end.
// A real position inside the song always takes precedence over our estimate.
// Called only with the room operation lock held.
func (r *Room) heldAtEnd(report Feedback) bool {
	st := r.Status()
	d := st.Current.Song.DurationMS
	if !report.Playing || report.Paused || report.Foreign || !report.Sent || d <= 0 || st.Position < d || (report.Position > 0 && report.Position < d) {
		r.endSince = time.Time{}
		return false
	}
	now := r.now()
	if r.endSince.IsZero() {
		r.endSince = now
		return false
	}
	return now.Sub(r.endSince) >= 8*time.Second
}

// Tick is called on a per-room goroutine. A cloud outage is never
// interpreted as a track ending. The audible state is checked separately
// from the local timeline so two rooms never block each other.
func (r *Room) Tick(ctx context.Context) {
	if !r.op.TryLock() {
		return
	}
	defer r.op.Unlock()
	st := r.Status()
	if !st.Playing {
		return
	}
	d := st.Current.Song.DurationMS
	endReason := ""
	if r.device != nil {
		now := r.now()
		interval := 2200 * time.Millisecond
		if r.localClock || !r.replyAt.IsZero() || r.lastReport.Equal(r.startedAt) {
			// Take a baseline on a new stream. Only local clocks and
			// brief checks while Xiao AI answers keep this faster pace.
			interval = 500 * time.Millisecond
		}
		if now.Sub(r.lastReport) < interval && (r.tailAt.IsZero() || now.Before(r.tailAt)) {
			return
		}
		if now.Sub(r.lastReport) > 7*time.Second {
			r.endSince = time.Time{}
			r.tailAt = time.Time{}
		}
		r.mu.Lock()
		if r.urgent {
			r.mu.Unlock()
			return
		}
		poll, cancel := context.WithCancel(ctx)
		r.pollCancel = cancel
		r.mu.Unlock()
		report, err := r.device.Report(poll)
		r.mu.Lock()
		r.pollCancel = nil
		r.mu.Unlock()
		interrupted := poll.Err() != nil
		cancel()
		if interrupted {
			return
		}
		r.lastReport = now
		if err != nil || ctx.Err() != nil {
			r.endSince = time.Time{}
			r.tailAt = time.Time{}
			if ctx.Err() != nil {
				return
			}
			r.missed++
			if r.missed >= 3 {
				if r.localClock || !r.quietAt.IsZero() {
					r.device.Release()
				}
				r.put(r.Snapshot(), false)
				r.lost(ctx, st.Current, "连续 3 次未能获取音箱状态", "暂时无法确认音箱状态，已保留进度。请检查网络后再继续")
			}
			return
		}
		r.missed = 0
		if report.Finished {
			// A local sender knows exactly when it has drained the last
			// track. Keep its connections for the next song, if any.
			r.finishTrack(ctx, st, "播放设备已播完当前音频")
			if !r.Status().Playing {
				r.device.Release()
			}
			return
		}
		if report.Foreign {
			r.device.Release()
			r.put(r.Snapshot(), false)
			if !r.now().Before(r.nativeUntil) {
				r.lost(ctx, st.Current, "音箱切换到了其他音源", "音箱正在播放其他内容，已保留你的队列")
			}
			return
		}
		if r.interrupted(ctx, report, now) {
			return
		}
		// A local sender consumes its queue only on an explicit Finished.
		if !r.localClock && r.inSilentTail(report) {
			endReason = "原曲已完整发送，按音频帧时长在静音段内切歌，防止音箱重播开头"
		} else if !r.localClock && r.heldAtEnd(report) {
			endReason = "音频已完整发送，进度到达末尾后音箱仍连续 8 秒以上报告在播"
		}
		if report.Playing && endReason == "" {
			r.mu.Lock()
			if report.Volume >= 0 {
				r.snap.Volume = report.Volume
			}
			d = r.snap.Queue.Current.Song.DurationMS
			if report.Position > 0 && (d <= 0 || report.Position < d) {
				r.snap.Position = report.Position
				r.since = r.now()
			}
			r.mu.Unlock()
			if r.now().Sub(r.lastSave) > 12*time.Second {
				r.persist()
			}
			return
		}
		st = r.Status()
		// Dropping the URL cannot stop a speaker playing buffered data.
		// Silence it before resolving another song, even at the end of a list.
		if endReason != "" {
			if err := r.pauseAtEnd(ctx); err != nil {
				r.device.Release()
				r.put(r.Snapshot(), false)
				if !errors.Is(err, ErrAlreadyPaused) {
					r.lost(ctx, st.Current, "曲末暂停未确认", Message(err))
				}
				return
			}
		}
		r.device.Release()
	} else if d == 0 || st.Position < d {
		return
	}
	r.finishTrack(ctx, st, endReason)
}

func (r *Room) finishTrack(ctx context.Context, st Status, endReason string) {
	s := r.Snapshot()
	s.Ended = true
	s.Position = st.Current.Song.DurationMS
	r.put(s, false)
	if s.Queue.Finish || !s.Queue.HasNext() {
		return
	}
	act := Action{Kind: "next"}
	if s.Queue.mode() == One {
		act.Kind = "resume"
		act.voice = s.Queue.Current.Voice
	}
	r.working(act.Kind)
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c = r.startTrace(c, s.Queue.Current.Owner, "自动续播", act)
	if endReason != "" {
		diagnostic.Start(c, "input", "判断曲目结束", endReason)
	}
	err := r.apply(c, s.Queue.Current.Owner, act, r.now())
	if errors.Is(err, music.ErrUnclaimed) {
		diagnostic.Start(c, "output", "结束续播", "没有可播放的同版整曲，已保留原队列")
		diagnostic.Pass(c)
		r.complete(nil)
		return
	}
	if errors.Is(err, ErrEnd) {
		err = nil
	}
	diagnostic.End(c, Message(err))
	r.complete(err)
}
