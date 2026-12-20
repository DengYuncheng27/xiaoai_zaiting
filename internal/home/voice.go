package home

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"
	"zaiting/internal/intent"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

// Only the watermark is kept here. Accepted music commands can be shown
// in the room's in-memory diagnostics. Never persist speech or replies.
// The first successful read after activation seeds it without replaying history.
type cursor struct {
	initialised bool
	stamp       int64
	lastID      string
}

type heard struct {
	owner  string // captured when the speaker submitted this batch
	action player.Action
	stamp  int64
	volume bool // native volume change, never forwarded as a player command
	retry  bool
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
	if first {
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
		if intent.VolumeAdjustment(r.Query) {
			if len(batch) == 0 {
				batch = append(batch, heard{stamp: r.Time, volume: true})
			}
			if batch[0].volume {
				continue
			}
			break
		}
		act, err := player.InterpretVoice(r.Query)
		if err != nil {
			break
		}
		if len(batch) > 0 && batch[0].volume {
			// A volume adjustment must not supersede a pause from this poll.
			if act.Kind == "pause" || act.Kind == "stop" {
				return []heard{{action: act, stamp: r.Time}}
			}
			break
		}
		if len(batch) > 0 && act.Kind != "enqueue" {
			// A new playback request followed immediately by "next" supplies
			// the queue to which those bookings belong.
			if batch[0].action.Kind == "enqueue" && (act.Kind == "play" || act.Kind == "start") {
				batch = append(batch, heard{action: act, stamp: r.Time})
			}
			break
		}
		batch = append(batch, heard{action: act, stamp: r.Time})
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
	turns := make(chan []heard)
	var wg sync.WaitGroup
	wg.Go(func() {
		processVoice(ctx, turns, func(c context.Context, turn heard) error {
			// The voice setting is independent of browser selections.
			if turn.owner == "" {
				return nil
			}
			return a.voiceAction(c, d, p, turn.owner, turn)
		})
	})
	defer wg.Wait()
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
		started := time.Now()
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		recs, err := a.mi.Conversations(c, d.Device, d.Hardware, 5)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if misses == 0 && xiaomi.Hiccup(err) {
				misses++
				delay = 150 * time.Millisecond
				continue
			}
			misses++
			if misses >= 2 {
				a.voiceState(d.ID, "offline")
			}
			delay = time.Second << min(misses, 5)
			continue
		}
		misses = 0
		// Poll from the start of the previous read. A long cloud call
		// should not add another full interval before seeing a request.
		delay = max(150*time.Millisecond, 500*time.Millisecond-time.Since(started))
		batch := v.take(recs, time.Now())
		owner := a.identities.voice()
		if a.services.For(owner).Default() == "" {
			a.voiceState(d.ID, "account")
		} else {
			a.voiceState(d.ID, "ready")
		}
		if len(batch) == 0 {
			continue
		}
		for i := range batch {
			batch[i].owner = owner
		}
		select {
		case turns <- batch:
		case <-ctx.Done():
			return
		}
	}
}

// Poll even during a slow search. Dispatch in order on one speaker and
// interrupt pending playback as soon as a newer pause or stop is heard.
func processVoice(ctx context.Context, turns <-chan []heard, apply func(context.Context, heard) error) {
	var pending []heard
	var done <-chan struct{}
	var cancel context.CancelCauseFunc
	for {
		if done == nil && len(pending) != 0 {
			turn := pending[0]
			pending = pending[1:]
			done, cancel = startTurn(ctx, turn, apply)
		}
		select {
		case <-ctx.Done():
			if done != nil {
				<-done
			}
			return
		case <-done:
			done = nil
		case batch, ok := <-turns:
			if !ok {
				if done != nil {
					cancel(nil)
					<-done
				}
				return
			}
			if len(batch) == 0 {
				continue
			}
			if kind := batch[0].action.Kind; kind == "pause" || kind == "stop" {
				pending = nil
				if done != nil {
					cancel(player.ErrVoiceStopped)
				}
			}
			// Xiaomi returns at most five records. Bound the backlog even
			// if its clock or request IDs misbehave.
			pending = append(pending, batch...)
			pending = pending[max(0, len(pending)-16):]
		}
	}
}

func startTurn(ctx context.Context, turn heard, apply func(context.Context, heard) error) (<-chan struct{}, context.CancelCauseFunc) {
	c, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel(nil)
		if errors.Is(apply(c, turn), player.ErrBusy) {
			select {
			case <-c.Done():
			case <-time.After(400 * time.Millisecond):
				turn.retry = true
				_ = apply(c, turn)
			}
		}
	}()
	return done, cancel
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
	if a.canGroup() || a.outputs != nil {
		wg.Go(func() { a.runGroup(ctx) })
	}
	if a.mi != nil {
		wg.Go(func() { a.mi.Run(ctx) })
	}
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		a.mu.RLock()
		rooms := slices.Concat(a.speakers, a.desktops)
		rooms = slices.DeleteFunc(rooms, func(d speaker) bool { return a.removed(d.ID) })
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
						if a.routing.TryRLock() {
							p.Tick(child)
							a.routing.RUnlock()
						}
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
