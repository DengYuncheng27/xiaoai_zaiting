package player

import (
	"math/rand/v2"
	"slices"
)

const (
	Order   = "order"
	Loop    = "loop"
	One     = "one"
	Shuffle = "shuffle"
)

var modeNames = map[string]string{Order: "顺序播放", Loop: "列表循环", One: "单曲循环", Shuffle: "随机播放"}

func (q Queue) mode() string {
	if modeNames[q.Mode] == "" {
		return Order
	}
	return q.Mode
}
func (q Queue) cycling() bool     { return q.mode() != Order && len(q.Base) > 0 }
func (q Queue) hasPrevious() bool { return len(q.History) > 0 || (q.cycling() && len(q.Base) > 1) }

// Older releases could keep both a reservation and a later copy of the
// recording, or schedule a daily list over an existing one. Don't rebuild
// the saved order (especially a shuffled order) when correcting those.
func (q *Queue) restoreRequests() {
	if len(q.Base) > 0 {
		q.DailyFor = ""
		q.DailyProvider, q.DailyLinkedMS, q.VoiceDaily = "", 0, false
	}
	reserved := map[string]bool{}
	if q.Current.Inserted {
		reserved[q.Current.Song.ID] = true
	}
	for _, it := range q.Next {
		if it.Inserted {
			reserved[it.Song.ID] = true
		}
	}
	if len(reserved) == 0 {
		return
	}
	seen := map[string]bool{}
	for _, id := range q.Promoted {
		seen[id] = true
	}
	for _, it := range q.Base {
		id := it.Song.ID
		if reserved[id] && !seen[id] {
			q.Promoted = append(q.Promoted, id)
			seen[id] = true
		}
	}
	booked := map[string]bool{}
	q.Next = slices.DeleteFunc(q.Next, func(it Item) bool {
		id := it.Song.ID
		if !it.Inserted {
			return reserved[id]
		}
		if booked[id] {
			return true
		}
		booked[id] = true
		return false
	})
}

// Upgrade a saved pre-mode queue once. History is bounded, so any older
// songs outside that history only return after starting the list again.
func (q *Queue) restoreBase() {
	if len(q.Base) > 0 || q.Empty() {
		return
	}
	add := func(it *Item) {
		if !it.Inserted && it.Song.ID != "" {
			it.Slot = len(q.Base) + 1
			q.Base = append(q.Base, *it)
		}
	}
	for i := range q.History {
		add(&q.History[i])
	}
	add(&q.Current)
	for i := range q.Next {
		add(&q.Next[i])
	}
}

func (q Queue) startIndex(a Action, length int) (int, error) {
	if a.Value < 0 || a.Value >= int64(length) {
		return 0, ErrChanged
	}
	if q.mode() == Shuffle && !a.Picked && a.Value == 0 && length > 1 {
		return rand.IntN(length), nil
	}
	return int(a.Value), nil
}

func mix(items []Item, avoid string) {
	rand.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
	if len(items) > 1 && items[0].Song.ID == avoid {
		for i, it := range items {
			if it.Song.ID != avoid {
				items[0], items[i] = items[i], items[0]
				break
			}
		}
	}
}

// A mode change never pushes audio. Keep explicit "play next" requests
// in front. Rebuild only the playlist portion, in its original order.
func (q *Queue) setMode(mode string) error {
	if modeNames[mode] == "" {
		return ErrInvalid
	}
	prev := q.mode()
	q.Mode = mode
	if (prev == Shuffle) == (mode == Shuffle) || len(q.Base) == 0 {
		return nil
	}
	q.arrange()
	return nil
}
func (q *Queue) arrange() {
	var pinned, rest []Item
	taken := make(map[string]bool, len(q.Promoted))
	for _, id := range q.Promoted {
		taken[id] = true
	}
	if q.Current.Inserted {
		taken[q.Current.Song.ID] = true
	}
	for _, it := range q.Next {
		if it.Inserted {
			pinned = append(pinned, it)
			taken[it.Song.ID] = true
		}
	}
	slot := q.Current.Slot
	if slot == 0 {
		for _, it := range slices.Backward(q.History) {
			if it.Slot != 0 {
				slot = it.Slot
				break
			}
		}
	}
	if slot == 0 {
		slot = q.Anchor
	}
	for _, it := range q.Base {
		if it.Slot == slot || (q.Mode != Shuffle && it.Slot <= slot) {
			continue
		}
		if taken[it.Song.ID] {
			continue
		}
		rest = append(rest, it)
	}
	if q.Mode == Shuffle {
		mix(rest, q.Current.Song.ID)
	}
	q.Next = append(pinned, rest...)
}

func (q *Queue) nextRound() {
	if len(q.Next) > 0 || !q.cycling() {
		return
	}
	q.Promoted = nil
	q.Next = slices.Clone(q.Base)
	if q.Mode != Shuffle && len(q.Next) > 1 && q.Current.Inserted && q.Current.matches(q.Next[0].Song) {
		q.Next = q.Next[1:]
	}
	if q.Mode == Shuffle {
		mix(q.Next, q.Current.Song.ID)
	}
}

func (q *Queue) remove(index int) {
	removed := q.Next[index]
	q.Next = slices.Delete(q.Next, index, index+1)
	if removed.Slot != 0 {
		q.Base = slices.DeleteFunc(q.Base, func(it Item) bool { return it.Slot == removed.Slot })
		q.History = slices.DeleteFunc(q.History, func(it Item) bool { return it.Slot == removed.Slot })
	}
}
