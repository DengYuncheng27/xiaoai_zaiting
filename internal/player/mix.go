package player

import (
	"context"
	"zaiting/internal/music"
)

func (q Queue) mixing() bool { return len(q.Base) > 0 && q.Base[0].Reason != "" }

// A temporary request may belong to a different platform. The station
// belongs to the underlying queue, including while paused or interrupted.
func (q Queue) mixProvider() string {
	if !q.mixing() {
		return ""
	}
	if source := q.Base[0].Song.Source; source != "" {
		return source
	}
	return music.NetEase
}

// A roommate's recent plays on this output must not tune this station.
func (r *Room) newMix(ctx context.Context, member, provider string) (music.Collection, error) {
	r.mu.RLock()
	var ids []string
	for _, it := range r.recent {
		if it.Owner != member {
			continue
		}
		ids = append(ids, it.Song.ID)
		if len(ids) == maxHistory {
			break
		}
	}
	r.mu.RUnlock()
	return music.Mix(ctx, r.lib, member, provider, ids)
}

// Only order mode rolls into a new batch. Explicit loop modes keep the
// user's chosen rotation. Retain back navigation, not old rotation slots.
func (r *Room) refill(ctx context.Context, q *Queue) error {
	first := q.Base[0]
	if err := music.CheckBinding(r.lib, first.Owner, first.Song.Source, first.LinkedMS); err != nil {
		return err
	}
	list, err := r.newMix(ctx, first.Owner, first.Song.Source)
	if err != nil {
		return err
	}
	if first.LinkedMS != 0 && len(list.Songs) > 0 && list.Songs[0].LinkedMS != first.LinkedMS {
		return music.ErrBinding
	}
	if len(list.Songs) == 1 && q.Current.Song.ID == list.Songs[0].ID {
		return ErrEnd
	}
	q.remember()
	past := q.History
	for i := range past {
		past[i].Slot = 0
	}
	skips := q.SkippedPicks
	if err = q.replace(list, first.Owner, 0, first.Voice); err != nil {
		return err
	}
	q.History = past
	q.SkippedPicks = skips
	return nil
}

// Two quick skips of discoveries postpone the next discovery by a couple
// of familiar songs. Never remove a track, move a booking or send feedback
// to the music service. A completed discovery resets the streak.
func (q *Queue) tuneMix(quick bool) {
	if !q.mixing() || !q.Current.Fresh || q.mode() != Order {
		return
	}
	if !quick {
		q.SkippedPicks = 0
		return
	}
	q.SkippedPicks++
	if q.SkippedPicks < 2 {
		return
	}
	for i, it := range q.Next {
		if !it.Fresh {
			continue
		}
		j := i
		for j+1 < len(q.Next) && j < i+2 && !q.Next[j+1].Fresh && !q.Next[j+1].Inserted {
			j++
		}
		// Keep a familiar song between discoveries after the move.
		if j > i && j+1 < len(q.Next) && q.Next[j+1].Fresh {
			j--
		}
		if j > i {
			copy(q.Next[i:j], q.Next[i+1:j+1])
			q.Next[j] = it
			q.SkippedPicks = 0
		}
		return
	}
}
