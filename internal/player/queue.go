// Package player models a listening session for ONE speaker.
package player

import (
	"slices"
	"zaiting/internal/music"
	"zaiting/internal/online"
)

type Item struct {
	music.Choice
	Slot     int        `json:"slot,omitempty"`
	Song     music.Song `json:"song"`
	Owner    string     `json:"owner"`
	LinkedMS int64      `json:"linkedMS,omitempty"`
	From     string     `json:"from"`
	Inserted bool       `json:"inserted,omitempty"`
	Voice    bool       `json:"voice,omitempty"` // retain the fallback policy for booked and queued songs
}

type Queue struct {
	Mode         string `json:"mode,omitempty"`
	SkippedPicks int    `json:"skippedPicks,omitempty"`
	Base         []Item `json:"base,omitempty"`
	Current      Item   `json:"current"`
	History      []Item `json:"history,omitempty"`
	Next         []Item `json:"next,omitempty"`
	// Promoted contains only IDs from Base brought forward for this round.
	// Rebuilding the order must not recreate those songs later in the round.
	Promoted []string `json:"promoted,omitempty"`
	// Retain the last regular slot even after a long run of requests has
	// displaced every playlist entry from the bounded back-button history.
	Anchor int `json:"anchor,omitempty"`
	// DailyFor is resolved lazily, so an explicit request is never delayed
	// or silenced by an unavailable recommendation service.
	DailyFor      string `json:"dailyFor,omitempty"`
	DailyProvider string `json:"dailyProvider,omitempty"`
	DailyLinkedMS int64  `json:"dailyLinkedMS,omitempty"`
	VoiceDaily    bool   `json:"voiceDaily,omitempty"`
	Finish        bool   `json:"finish,omitempty"`
}

const maxHistory = 50

func (q Queue) clone() Queue {
	q.Base = slices.Clone(q.Base)
	q.Promoted = slices.Clone(q.Promoted)
	q.Next = slices.Clone(q.Next)
	q.History = slices.Clone(q.History)
	return q
}
func (q Queue) Empty() bool { return q.Current.Song.ID == "" }
func (q Queue) HasNext() bool {
	return len(q.Next) > 0 || q.DailyFor != "" || q.mixing() || q.cycling() || q.mode() == One && !q.Empty()
}
func (q *Queue) remember() {
	if q.Empty() {
		return
	}
	if q.Current.Slot != 0 {
		q.Anchor = q.Current.Slot
	}
	q.History = append(q.History, q.Current)
	if len(q.History) > maxHistory {
		q.History = slices.Clone(q.History[len(q.History)-maxHistory:])
	}
}
func (q *Queue) replace(list music.Collection, member string, start int, voice bool) error {
	if len(list.Songs) == 0 {
		return online.ErrEmpty
	}
	if start < 0 || start >= len(list.Songs) {
		return ErrChanged
	}
	items := make([]Item, 0, len(list.Songs))
	for i, s := range list.Songs {
		it := queued(s, member, voice)
		it.Slot, it.From = i+1, list.Name
		if len(list.Mix) == len(list.Songs) {
			it.Choice = list.Mix[i]
		}
		items = append(items, it)
	}
	*q = Queue{Mode: q.mode(), Base: items, Current: items[start], Next: slices.Clone(items[start+1:]), History: slices.Clone(items[max(0, start-maxHistory):start])}
	if q.Mode == Shuffle && !q.mixing() {
		q.History = nil
		q.arrange()
	}
	return nil
}

// A voice substitution can change the platform ID while still promoting
// the same recording. A manual web pick keeps its exact identity.
func (it Item) matches(song music.Song) bool {
	return it.Song.ID == song.ID || it.Voice && it.Song.Source != song.Source && music.SameRecording(it.Song, song)
}

func (q *Queue) promote(request Item) {
	for _, it := range q.Base {
		if request.matches(it.Song) && !slices.Contains(q.Promoted, it.Song.ID) {
			q.Promoted = append(q.Promoted, it.Song.ID)
		}
	}
	q.Next = slices.DeleteFunc(q.Next, func(it Item) bool { return request.matches(it.Song) })
}

func (q *Queue) insert(it Item, mode string, correcting bool) bool {
	it.Inserted = true
	waiting := mode == "enqueue" && !q.Empty()
	if waiting && slices.ContainsFunc(q.Next, func(song Item) bool { return song.Inserted && it.matches(song.Song) }) {
		// Booking the same recording again never overtakes earlier requests.
		return false
	}
	q.promote(it)
	if waiting {
		index := 0
		for index < len(q.Next) && q.Next[index].Inserted {
			index++
		}
		it.From = "预约播放"
		q.Next = slices.Insert(q.Next, index, it)
		q.Finish = false
		return false
	}
	if !correcting {
		q.remember()
	}
	it.From = "临时点歌"
	q.Current = it
	q.Finish = mode == "only"
	if len(q.Base) == 0 && len(q.Next) == 0 && q.DailyFor == "" && !q.Finish {
		q.DailyFor = it.Owner
		q.DailyProvider, q.DailyLinkedMS = it.Song.Source, it.LinkedMS
		q.VoiceDaily = it.Voice
	}
	return true
}
func (q *Queue) forward() error {
	if len(q.Next) == 0 {
		return ErrEnd
	}
	q.remember()
	q.Current = q.Next[0]
	q.Next = q.Next[1:]
	q.Finish = false
	return nil
}
func (q *Queue) back() error {
	if len(q.History) == 0 {
		if q.hasPrevious() {
			last := len(q.Base) - 1
			if q.Current.Slot == q.Base[last].Slot {
				last--
			}
			q.Current = q.Base[last]
			q.Finish = false
			q.arrange()
			return nil
		}
		return ErrPrevious
	}
	q.Next = slices.Insert(q.Next, 0, q.Current)
	q.Current = q.History[len(q.History)-1]
	q.History = q.History[:len(q.History)-1]
	q.Finish = false
	return nil
}
func (q *Queue) fillDaily(c music.Collection) error {
	heard := []Item{q.Current}
	for _, it := range q.History {
		if it.Inserted {
			heard = append(heard, it)
		}
	}
	var base, next []Item
	var promoted []string
	for _, s := range c.Songs {
		it := queued(s, q.DailyFor, q.VoiceDaily)
		it.Slot, it.From = len(base)+1, c.Name
		base = append(base, it)
		if slices.ContainsFunc(heard, func(prior Item) bool { return prior.matches(s) }) {
			promoted = append(promoted, s.ID)
		} else {
			next = append(next, it)
		}
	}
	if len(next) == 0 {
		return ErrEnd
	}
	q.Base, q.Next, q.Promoted, q.Anchor = base, next, promoted, 0
	if q.Mode == Shuffle {
		mix(q.Next, q.Current.Song.ID)
	}
	q.DailyFor = ""
	q.DailyProvider, q.DailyLinkedMS = "", 0
	q.VoiceDaily = false
	return nil
}

// The account generation belongs to the queue slot, not the song's metadata.
func queued(song music.Song, owner string, voice bool) Item {
	stamp := song.LinkedMS
	song.LinkedMS = 0
	return Item{Song: song, Owner: owner, Voice: voice, LinkedMS: stamp}
}
