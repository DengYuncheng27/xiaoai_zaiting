package media

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"zaiting/internal/output"
)

// One instance per playing room. The desktop-only path never touches the
// singleton Xiaomi cast. Keep the current MP3 segment in memory for late joins.
type mixed struct {
	bridge   *MiPlay
	key      string
	audio    []byte
	pcs, mi  []string
	epoch    time.Time
	duration time.Duration
	base     int64
}

type replaced struct{ error }

func didReplace(err error) bool { _, ok := err.(replaced); return ok }

func (b *MiPlay) split(ids []string) (pcs, mi []string) {
	for _, id := range ids {
		if b.Outputs.Has(id) {
			pcs = append(pcs, id)
		} else {
			mi = append(mi, id)
		}
	}
	return
}

func (m *mixed) prepare(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	for _, id := range ids {
		if _, ok := m.bridge.Outputs.Level(id, ""); !ok {
			return output.ErrOffline
		}
	}
	var wg sync.WaitGroup
	lengths := make([]time.Duration, len(ids))
	errs := make([]error, len(ids))
	for i, id := range ids {
		wg.Go(func() { lengths[i], errs[i] = m.bridge.Outputs.Prepare(ctx, id, m.key, m.audio) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return replaced{err}
		}
	}
	m.duration = lengths[0]
	return nil
}

func (m *mixed) arm(ctx context.Context, ids []string) error {
	var wg sync.WaitGroup
	errs := make([]error, len(ids))
	for i, id := range ids {
		wg.Go(func() { errs[i] = m.bridge.Outputs.Start(ctx, id, m.key, m.epoch) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
func (m *mixed) stopPC(ids []string) {
	for _, id := range ids {
		m.bridge.Outputs.Stop(id, m.key)
	}
}
func (m *mixed) stopMi(ctx context.Context) error {
	if len(m.mi) == 0 {
		return nil
	}
	_, err := m.bridge.call(ctx, castRequest{cmd: "stop", stream: m.key})
	if errors.Is(err, ErrSession) {
		return nil
	}
	return err
}

// Status is deliberately sampled after the long play/handshake POST.
// The path across Docker is short but not instantaneous. Slow samples must
// not move a clock that is already running.
func (m *mixed) sample(ctx context.Context, starting bool) (castState, error) {
	if len(m.mi) == 0 {
		return castState{}, nil
	}
	var s castState
	for i := 0; i < 5; i++ {
		t := time.Now()
		var err error
		s, err = m.bridge.call(ctx, castRequest{cmd: "status", stream: m.key})
		if err != nil {
			return s, err
		}
		rtt := time.Since(t)
		if s.StartInUS != nil && rtt <= 15*time.Millisecond {
			epoch := t.Add(rtt/2 + time.Duration(*s.StartInUS)*time.Microsecond)
			// Re-evaluate only a meaningful correction. Small network jitter
			// belongs in the clock measurements, not in the audio waveform.
			if starting || m.epoch.IsZero() || epoch.Sub(m.epoch).Abs() >= 2*time.Millisecond {
				m.epoch = epoch
				if !starting {
					for _, id := range m.pcs {
						if _, ok := m.bridge.Outputs.Level(id, m.key); ok {
							_ = m.bridge.Outputs.Start(ctx, id, m.key, m.epoch)
						}
					}
				}
			}
			return s, nil
		}
		if !starting || s.Done {
			break
		}
		select {
		case <-time.After(25 * time.Millisecond):
		case <-ctx.Done():
			return s, ctx.Err()
		}
	}
	if starting && len(m.pcs) != 0 {
		return s, errors.New("未获取到小爱播放时间，请检查妙播发送端版本")
	}
	return s, nil
}

func (m *mixed) begin(ctx context.Context) (castState, error) {
	if len(m.mi) == 0 {
		m.epoch = time.Now().Add(350 * time.Millisecond)
		return castState{}, nil
	}
	s, err := m.bridge.call(ctx, castRequest{cmd: "play", stream: m.key, members: m.mi, data: bytes.NewReader(m.audio), length: int64(len(m.audio))})
	if err != nil {
		return s, err
	}
	if len(m.pcs) == 0 {
		return s, nil
	}
	return m.sample(ctx, true)
}
func (m *mixed) result(s castState) castState {
	s.Members = append(slices.Clone(m.mi), m.pcs...)
	if s.Frames == nil {
		s.Frames = map[string]uint64{}
	}
	if s.Levels == nil {
		s.Levels = map[string]int{}
	}
	if !m.epoch.IsZero() {
		elapsed := max(0, time.Since(m.epoch))
		s.Elapsed = elapsed.Milliseconds()
		if len(m.mi) == 0 {
			s.Done = m.duration > 0 && elapsed >= m.duration
		}
	}
	s.Elapsed += m.base
	for _, id := range m.pcs {
		if v, ok := m.bridge.Outputs.Level(id, m.key); ok {
			s.Levels[id] = v
			s.Frames[id] = uint64(max(1, (s.Elapsed-m.base)*48))
		}
	}
	return s
}

func (g *Group) playMixed(ctx context.Context, key string, audio []byte) (castState, error) {
	m := &mixed{bridge: g.bridge, key: key, audio: audio}
	m.pcs, m.mi = g.bridge.split(g.members)
	if len(g.members) > 1 && slices.ContainsFunc(m.pcs, m.bridge.Outputs.Standalone) {
		return castState{}, ErrGroup
	}
	// During a skip or automatic advance, a sleeping computer must not
	// interrupt the remaining players. Initial selection still requires all.
	ready := m.pcs
	if g.stream != "" && len(g.members) > 1 {
		ready = slices.DeleteFunc(slices.Clone(ready), func(id string) bool { _, online := m.bridge.Outputs.Level(id, ""); return !online })
		if len(ready)+len(m.mi) == 0 {
			return castState{}, output.ErrOffline
		}
	}
	if err := m.prepare(ctx, ready); err != nil {
		m.stopPC(m.pcs)
		return castState{}, err
	}
	s, err := m.begin(ctx)
	if err == nil {
		err = m.arm(ctx, ready)
	}
	if err != nil {
		m.stopPC(m.pcs)
		if len(m.pcs) > 0 {
			cleanup, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			_ = m.stopMi(cleanup)
			return s, replaced{err}
		}
		return s, err
	}
	g.mixed = m
	return m.result(s), nil
}

// A PC waking up or reconnecting to an ongoing group can join at the
// current frame. Its old native process has already lost its lease.
func (m *mixed) rejoin(ctx context.Context) {
	if m.epoch.IsZero() || m.duration > 0 && time.Since(m.epoch) >= m.duration {
		return
	}
	for _, id := range m.pcs {
		if m.bridge.Outputs.Standalone(id) || !m.bridge.Outputs.Idle(id) {
			continue
		}
		one := []string{id}
		if m.prepare(ctx, one) == nil {
			if err := m.arm(ctx, one); err != nil {
				m.stopPC(one)
			}
		}
	}
}

func (g *Group) control(ctx context.Context, q castRequest) (castState, error) {
	m := g.mixed
	if m == nil || m.key != q.stream {
		return g.bridge.call(ctx, q)
	}
	switch q.cmd {
	case "members":
		return m.edit(ctx, q.members)
	case "stop":
		err := m.stopMi(ctx)
		if err == nil {
			m.stopPC(m.pcs)
			g.mixed = nil
		}
		return castState{}, err
	case "volume":
		var s castState
		var err error
		if len(m.mi) > 0 && (q.member == "" || slices.Contains(m.mi, q.member)) {
			s, err = g.bridge.call(ctx, q)
		} else if len(m.mi) > 0 {
			s, err = m.sample(ctx, false)
		}
		if err != nil {
			return s, err
		}
		for _, id := range m.pcs {
			if q.member == "" || q.member == id {
				if err = g.bridge.Outputs.Volume(ctx, id, m.key, q.volume); err != nil {
					return s, err
				}
			}
		}
		return m.result(s), nil
	case "status":
		s, err := m.sample(ctx, false)
		if err == nil && !s.Done {
			m.rejoin(ctx)
		}
		return m.result(s), err
	}
	return castState{}, ErrSession
}

func minus(all, remove []string) []string {
	return slices.DeleteFunc(slices.Clone(all), func(id string) bool { return slices.Contains(remove, id) })
}

// The first Xiaomi receiver establishes a new hardware clock. Re-cue the
// desktop players at the nearest MP3 frame, retaining the queue and offset.
// Other edits keep all existing decoders, timestamps and connections alive.
func (m *mixed) firstMi(ctx context.Context, next mixed) (castState, error) {
	pos := max(0, time.Since(m.epoch).Milliseconds())
	clip := Clip{data: m.audio, ready: len(m.audio)}
	start, offset, err := clip.Position(ctx, pos)
	if err != nil {
		return castState{}, err
	}
	next.audio, next.base = m.audio[start:], m.base+offset
	next.epoch = time.Time{}
	if err = next.prepare(ctx, next.pcs); err == nil {
		var s castState
		s, err = next.begin(ctx)
		if err == nil {
			err = next.arm(ctx, next.pcs)
		}
		if err == nil {
			m.stopPC(minus(m.pcs, next.pcs))
			*m = next
			return m.result(s), nil
		}
	}
	cleanup, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	_ = next.stopMi(cleanup)
	next.stopPC(minus(next.pcs, m.pcs))
	// Restore only the original desktop players whose buffers were replaced.
	for _, id := range m.pcs {
		if slices.Contains(next.pcs, id) && m.prepare(cleanup, []string{id}) == nil {
			_ = m.arm(cleanup, []string{id})
		}
	}
	return castState{}, err
}

func (m *mixed) edit(ctx context.Context, ids []string) (castState, error) {
	next := *m
	next.pcs, next.mi = m.bridge.split(ids)
	if len(m.mi) == 0 && len(next.mi) > 0 {
		return m.firstMi(ctx, next)
	}
	add := minus(next.pcs, m.pcs)
	committed := false
	defer func() {
		if !committed {
			m.stopPC(add)
		}
	}()
	if err := next.prepare(ctx, add); err != nil {
		return castState{}, err
	}
	var s castState
	var err error
	if len(m.mi) > 0 {
		s, err = nextClock(ctx, m, &next)
		if err != nil {
			return castState{}, err
		}
	}
	if err = next.arm(ctx, add); err != nil {
		return castState{}, err
	}
	switch {
	case len(next.mi) == 0:
		err = m.stopMi(ctx)
	case !sameMembers(next.mi, m.mi):
		s, err = m.bridge.call(ctx, castRequest{cmd: "members", stream: m.key, members: next.mi})
		if errors.Is(err, ErrConnect) || errors.Is(err, ErrBridge) {
			check, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			current, e := m.bridge.call(check, castRequest{cmd: "status", stream: m.key})
			if e == nil && sameMembers(next.mi, current.Members) {
				s, err = current, nil
			}
		}
		if err == nil && !sameMembers(next.mi, s.Members) {
			err = ErrConnect
		}
	}
	if err != nil {
		return castState{}, err
	}
	m.stopPC(minus(m.pcs, next.pcs))
	*m = next
	committed = true
	return m.result(s), nil
}

func nextClock(ctx context.Context, m, next *mixed) (castState, error) {
	// Sample the current receivers even when the pending edit removes all
	// Xiaomi members. Old senders can still run Xiaomi-only groups.
	clock := *m
	clock.pcs = next.pcs
	s, err := clock.sample(ctx, len(next.pcs) > 0 && len(m.pcs) == 0)
	if err == nil {
		next.epoch = clock.epoch
	}
	return s, err
}
