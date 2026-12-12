package player

import (
	"context"
	"errors"
	"time"
	"zaiting/internal/diagnostic"
)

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
	overdue := false
	if r.device != nil {
		interval := 2200 * time.Millisecond
		if r.localClock {
			// Desktop outputs and shared groups report locally.
			interval = 500 * time.Millisecond
		}
		if r.now().Sub(r.lastReport) < interval {
			return
		}
		if r.now().Sub(r.lastReport) > 7*time.Second {
			r.endSince = time.Time{}
		}
		r.lastReport = r.now()
		report, err := r.device.Report(ctx)
		if ctx.Err() != nil {
			r.endSince = time.Time{}
			return
		}
		if err != nil {
			r.endSince = time.Time{}
			r.missed++
			if r.missed >= 3 {
				if r.localClock {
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
			r.finishTrack(ctx, st, false)
			if !r.Status().Playing {
				r.device.Release()
			}
			return
		}
		if report.Foreign {
			r.device.Release()
			r.put(r.Snapshot(), false)
			r.lost(ctx, st.Current, "音箱切换到了其他音源", "音箱正在播放其他内容，已保留你的队列")
			return
		}
		overdue = r.heldAtEnd(report)
		if report.Playing && !overdue {
			r.quiet = 0
			r.mu.Lock()
			if report.Volume >= 0 {
				r.snap.Volume = report.Volume
			}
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
		// A short silent interval can be a voice assistant interruption.
		nearEnd := d > 0 && st.Position >= max(d-3500, 0)
		// A QH2P can signal both a manual pause and natural completion as
		// status 2 without timing. Advance only at the actual duration boundary.
		atBoundary := d > 0 && st.Position >= d-250 && report.Position < 0
		if !nearEnd || report.Paused && !atBoundary {
			r.quiet++
			if r.quiet < 2 {
				return
			}
			r.device.Release()
			s := r.Snapshot()
			if report.Position >= 0 && report.Position < d && report.Paused {
				s.Position = report.Position
			}
			r.put(s, false)
			return
		}
		r.device.Release()
	} else if d == 0 || st.Position < d {
		return
	}
	r.finishTrack(ctx, st, overdue)
}

func (r *Room) finishTrack(ctx context.Context, st Status, overdue bool) {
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
	}
	r.working(act.Kind)
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c = r.startTrace(c, s.Queue.Current.Owner, "自动续播", act)
	if overdue {
		diagnostic.Start(c, "input", "判断曲目结束", "音频已完整发送，进度到达末尾后音箱仍连续 8 秒以上报告在播")
	}
	err := r.apply(c, s.Queue.Current.Owner, act, r.now())
	if errors.Is(err, ErrEnd) {
		err = nil
	}
	diagnostic.End(c, Message(err))
	r.complete(err)
}
