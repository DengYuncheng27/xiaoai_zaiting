package player

import (
	"context"
	"errors"

	"zaiting/internal/diagnostic"
	"zaiting/internal/music"
	"zaiting/internal/online"
)

func unavailableAudio(err error) bool {
	return errors.Is(err, online.ErrRestricted) || errors.Is(err, online.ErrTrial) || errors.Is(err, online.ErrNoAudio)
}

// Only live requests that start audio can mask a system answer. A queued
// song's Voice bit controls source matching, never future speaker control.
func (r *Room) takesPlayback(a Action) bool {
	switch a.Kind {
	case "start", "play", "only":
		return true
	case "enqueue":
		return r.snap.Queue.Empty() || r.snap.Ended
	case "next":
		return !r.snap.Queue.Empty() && r.snap.Queue.HasNext()
	case "previous":
		return r.snap.Queue.hasPrevious()
	}
	return false
}

// push only tries a substitute before any speaker operation. A link
// obtained when booking can expire, and a valid URL can still fail MP3
// validation. Neither means the listener asked for a different song.
func (r *Room) push(ctx context.Context, s *Snapshot, replace, allowFallback bool) (Delivery, error) {
	it := s.Queue.Current
	if err := music.CheckBinding(r.lib, it.Owner, it.Song.Source, it.LinkedMS); err != nil {
		return Delivery{}, err
	}
	d, err := r.device.Push(ctx, it, s.Position, replace)
	services, ok := r.lib.(*music.Services)
	if !allowFallback || !ok || err == nil || d.Interrupted || !(d.SourceFailed || unavailableAudio(err)) {
		return d, err
	}
	if e := music.CheckBinding(r.lib, it.Owner, it.Song.Source, it.LinkedMS); e != nil {
		return d, e
	}
	diagnostic.Warn(ctx, music.PlatformLabel(it.Song.ID)+" · 原音频不可用")
	// A paused song must retain its identity and exact time base.
	if s.Position != 0 || ctx.Err() != nil {
		return d, music.ErrUnclaimed
	}
	alt, err := services.VoiceSong(ctx, it.Owner, "", it.Song)
	if err != nil {
		return d, err
	}
	if e := music.CheckBinding(r.lib, it.Owner, it.Song.Source, it.LinkedMS); e != nil {
		return d, e
	}
	it.LinkedMS, alt.LinkedMS = alt.LinkedMS, 0
	it.Song = alt
	diagnostic.Song(ctx, alt.Title, alt.Artist)
	d, err = r.device.Push(ctx, it, 0, replace)
	if err != nil {
		if !d.Interrupted && (d.SourceFailed || unavailableAudio(err)) {
			diagnostic.Warn(ctx, "同版音频也不可用")
			return d, music.ErrUnclaimed
		}
		return d, err
	}
	// Keep the original playlist and its slots intact for the next round.
	// The live queue and history reflect the recording actually delivered.
	s.Queue.Current = it
	if it.Inserted {
		s.Queue.promote(it)
	}
	return d, nil
}
