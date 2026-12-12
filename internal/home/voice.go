package home

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

// Only the watermark is kept. Do not persist raw speech or assistant replies.
// The first successful read after activation seeds it without replaying history.
type cursor struct {
	initialised bool
	stamp       int64
	lastID      string
}

type heard struct {
	action player.Action
	stamp  int64
}

// A poll can include several requests made while the previous song was
// loading. Keep consecutive bookings in spoken order, but never replay
// superseded playback commands or start music after a stop or unrelated turn.
func (v *cursor) take(records []xiaomi.Record, now time.Time) []heard {
	var fresh []xiaomi.Record
	for _, r := range records {
		if r.Time > v.stamp && r.Time <= now.Add(5*time.Second).UnixMilli() {
			fresh = append(fresh, r)
		}
	}
	first := !v.initialised
	v.initialised = true
	if len(fresh) == 0 {
		return nil
	}
	slices.SortStableFunc(fresh, func(a, b xiaomi.Record) int { return cmp.Compare(b.Time, a.Time) })
	lastID := v.lastID
	v.stamp, v.lastID = fresh[0].Time, fresh[0].RequestID
	if first || v.lastID != "" && v.lastID == lastID {
		return nil
	}
	var batch []heard
	seen := map[string]bool{lastID: true}
	for _, r := range fresh {
		if now.UnixMilli()-r.Time > 12500 {
			break
		}
		if r.RequestID != "" {
			if seen[r.RequestID] {
				continue
			}
			seen[r.RequestID] = true
		}
		act, err := player.Interpret(r.Query)
		if err != nil {
			break
		}
		if len(batch) > 0 && act.Kind != "enqueue" {
			// A new playback request followed immediately by "next" supplies
			// the queue to which those bookings belong.
			if batch[0].action.Kind == "enqueue" && (act.Kind == "play" || act.Kind == "start") {
				batch = append(batch, heard{act, r.Time})
			}
			break
		}
		batch = append(batch, heard{act, r.Time})
		if act.Kind != "enqueue" && act.Kind != "play" {
			break
		}
	}
	slices.Reverse(batch)
	return batch
}
func (a *App) voiceState(id, word string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.voice == nil {
		a.voice = map[string]string{}
	}
	a.voice[id] = word
}
func (a *App) listen(ctx context.Context, d speaker, p *player.Room) {
	var v cursor
	a.voiceState(d.ID, "connecting")
	delay := time.Duration(0)
	misses := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		recs, err := a.mi.Conversations(c, d.Device, d.Hardware, 5)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			misses++
			if misses >= 2 {
				a.voiceState(d.ID, "offline")
			}
			delay = time.Second << min(misses, 5)
			continue
		}
		misses = 0
		delay = 1200 * time.Millisecond
		batch := v.take(recs, time.Now())
		if !a.members.music.Linked() {
			a.voiceState(d.ID, "account")
			continue
		}
		a.voiceState(d.ID, "ready")
		if len(batch) == 0 {
			continue
		}
		// No speaker or caller chooses an identity for a voice request.
		owner := a.members.adminID()
		if owner == "" {
			continue
		}
		for _, turn := range batch {
			// Recheck between bookings in case the speaker was disabled.
			a.mu.RLock()
			enabled := slices.Contains(a.speakers, d)
			a.mu.RUnlock()
			if !enabled || ctx.Err() != nil {
				return
			}
			if time.Now().UnixMilli()-turn.stamp > 12500 {
				continue
			}
			if turn.action.Kind == "resume" && p.Status().Playing {
				// The app may still be waiting to notice a physical pause.
				p.Tick(ctx)
			}
			if e := p.Voice(ctx, owner, turn.action, time.Now().UnixMilli()-turn.stamp); errors.Is(e, player.ErrBusy) {
				select {
				case <-ctx.Done():
					return
				case <-time.After(400 * time.Millisecond):
				}
				_ = p.Voice(ctx, owner, turn.action, time.Now().UnixMilli()-turn.stamp)
			}
		}
	}
}

// Each room advances independently. Voice observers run only for opt-in
// devices; toggling a room discards any pending read and its old watermark.
func (a *App) Run(ctx context.Context) {
	if a.cfg.PairOnly {
		return
	}
	type worker struct {
		d      speaker
		cancel context.CancelFunc
	}
	workers := map[string]worker{}
	var wg sync.WaitGroup
	if a.mi != nil {
		wg.Go(func() { a.mi.Run(ctx) })
	}
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		a.mu.RLock()
		rooms := slices.Clone(a.speakers)
		a.mu.RUnlock()
		for id, w := range workers {
			if !slices.Contains(rooms, w.d) {
				w.cancel()
				delete(workers, id)
			}
		}
		for _, d := range rooms {
			if _, ok := workers[d.ID]; ok {
				continue
			}
			p := a.room(d.ID)
			if p == nil {
				continue
			}
			child, cancel := context.WithCancel(ctx)
			workers[d.ID] = worker{d, cancel}
			wg.Go(func() {
				t := time.NewTicker(600 * time.Millisecond)
				defer t.Stop()
				for {
					select {
					case <-child.Done():
						return
					case <-t.C:
						p.Tick(child)
					}
				}
			})
			if d.Voice && !a.cfg.Demo {
				wg.Go(func() { a.listen(child, d, p) })
			}
		}
		select {
		case <-ctx.Done():
			for _, w := range workers {
				w.cancel()
			}
			wg.Wait()
			return
		case <-tick.C:
		}
	}
}
