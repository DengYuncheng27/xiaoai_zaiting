package output

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"zaiting/internal/store"
)

type Pair struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Secret  string `json:"secret"`
	Level   int    `json:"level"`
	Catalog bool   `json:"catalog,omitempty"`
}
type Info struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Online      bool   `json:"online"`
	Level       int    `json:"level"`
	Bus         string `json:"bus,omitempty"`
	Computer    string `json:"computer,omitempty"`
	Alias       string `json:"alias,omitempty"`
	Offset      int    `json:"offset"`
	Added       bool   `json:"added"`
	Hidden      bool   `json:"hidden,omitempty"`
	Mirror      string `json:"mirror,omitempty"`
	FixedVolume bool   `json:"fixedVolume,omitempty"`
}
type Hub struct {
	mu    sync.RWMutex
	dir   string
	pairs []Pair
	byID  map[string]*device
	order []string
}
type device struct {
	item     registration
	restored bool
	config   *tls.Config
	level    atomic.Int32
	offset   atomic.Int32
	live     atomic.Pointer[link]
}
type link struct {
	*channel
	mu       sync.Mutex
	stream   string
	epoch    time.Time
	lease    time.Time
	clock    []sample
	feedback Reply
}
type sample struct {
	mid   time.Time
	rtt   time.Duration
	local int64
}

func New(pairs []Pair) (*Hub, error) {
	if len(pairs) == 0 || len(pairs) > 8 {
		return nil, ErrPair
	}
	h := &Hub{byID: map[string]*device{}, pairs: slices.Clone(pairs)}
	for _, p := range pairs {
		if p.Level < 0 || p.Level > 100 || h.byID[p.ID] != nil || strings.TrimSpace(p.Name) == "" || utf8.RuneCountInString(p.Name) > 40 ||
			p.Kind != "windows" && p.Kind != "mac" {
			return nil, ErrPair
		}
		cfg, err := credentials(p.ID, p.Secret, true)
		if err != nil {
			return nil, ErrPair
		}
		d := &device{config: cfg, item: registration{ID: p.ID, Name: p.Name, Kind: p.Kind, Added: !p.Catalog, Root: p.Catalog}}
		d.level.Store(int32(p.Level))
		h.byID[p.ID] = d
		h.order = append(h.order, p.ID)
	}
	return h, nil
}

func Open(dir string) (*Hub, error) {
	var pairs []Pair
	if err := store.Load(filepath.Join(dir, "outputs.json"), &pairs); err != nil {
		return nil, err
	}
	h := &Hub{byID: map[string]*device{}}
	var err error
	if len(pairs) > 0 {
		h, err = New(pairs)
		if err != nil {
			return nil, err
		}
	}
	h.dir = dir
	return h, h.restore()
}

// Install creates a new private file only. Never replace existing pairings.
func Install(dir string, r io.Reader) error {
	var pairs []Pair
	b, err := io.ReadAll(io.LimitReader(r, 8193))
	if err != nil || len(b) > 8192 || json.Unmarshal(b, &pairs) != nil {
		return ErrPair
	}
	if _, err := New(pairs); err != nil {
		return err
	}
	return store.SaveNew(filepath.Join(dir, "outputs.json"), pairs)
}

func (h *Hub) Has(id string) bool { return h.get(id) != nil }
func (h *Hub) Close() {
	if h == nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, d := range h.byID {
		if l := d.live.Swap(nil); l != nil {
			l.Close()
		}
	}
}

func (l *link) exchange(ctx context.Context, q Command, audio []byte) (Reply, error) {
	timeout := 2500 * time.Millisecond
	if q.Op == "load" {
		timeout = 16 * time.Second
	}
	deadline := time.Now().Add(timeout)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	_ = l.SetDeadline(deadline)
	q.Bytes = len(audio)
	var r Reply
	if l.w.Encode(q) != nil {
		return r, ErrOffline
	}
	if len(audio) > 0 {
		if _, err := l.Write(audio); err != nil {
			return r, ErrOffline
		}
	}
	if l.receive(&r) != nil {
		return r, ErrOffline
	}
	if !r.OK {
		return r, ErrPlayback
	}
	return r, nil
}

// Project the song origin into this specific sound card's monotonic time.
// Taking the median of the three shortest round trips rejects queueing delay
// in either direction. A sliding window keeps tracking independent clocks.
func estimate(clock []sample, origin time.Time) int64 {
	best := slices.Clone(clock)
	slices.SortFunc(best, func(a, b sample) int { return cmp.Compare(a.rtt, b.rtt) })
	var epochs []int64
	for _, s := range best[:min(3, len(best))] {
		epochs = append(epochs, s.local+origin.Sub(s.mid).Microseconds())
	}
	slices.Sort(epochs)
	return epochs[len(epochs)/2]
}
func (l *link) calibrate(ctx context.Context) error {
	for {
		t := time.Now()
		ping, err := l.exchange(ctx, Command{Op: "ping"}, nil)
		if err != nil {
			return err
		}
		if ping.Time <= 0 {
			return ErrPlayback
		}
		rtt := time.Since(t)
		l.clock = append(l.clock, sample{t.Add(rtt / 2), rtt, ping.Time})
		if len(l.clock) > 12 {
			l.clock = l.clock[1:]
		}
		if len(l.clock) >= 5 {
			return nil
		}
	}
}

func (l *link) sync(ctx context.Context, d *device, level int) error {
	if len(l.clock) == 0 {
		return ErrPlayback
	}
	origin := l.epoch.Add(time.Duration(d.offset.Load()) * time.Millisecond)
	reply, err := l.exchange(ctx, Command{Op: "sync", Epoch: estimate(l.clock, origin), Level: level}, nil)
	l.feedback = reply
	return err
}
func (d *device) serve(c *channel) {
	l := &link{channel: c}
	ctx := context.Background()
	if _, err := l.exchange(ctx, Command{Op: "probe"}, nil); err != nil {
		return
	}
	if old := d.live.Swap(l); old != nil {
		old.Close()
	}
	defer d.live.CompareAndSwap(l, nil)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for range ticker.C {
		l.mu.Lock()
		var err error
		switch {
		case l.stream == "":
			_, err = l.exchange(ctx, Command{Op: "probe"}, nil)
		case time.Since(l.lease) > 40*time.Second:
			_, err = l.exchange(ctx, Command{Op: "stop"}, nil)
			l.stream, l.epoch, l.clock = "", time.Time{}, nil
		case l.epoch.IsZero():
			err = l.calibrate(ctx)
		default:
			if err = l.calibrate(ctx); err == nil {
				err = l.sync(ctx, d, int(d.level.Load()))
			}
		}
		l.mu.Unlock()
		if err != nil {
			return
		}
	}
}

var errStale = errors.New("电脑扬声器已切换到其他歌曲")

func (h *Hub) apply(ctx context.Context, id, stream string, fn func(*device, *link) error) error {
	d := h.get(id)
	if d == nil {
		return ErrPair
	}
	l := d.live.Load()
	if l == nil {
		return ErrOffline
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if d.live.Load() != l {
		return ErrOffline
	}
	if stream != "" && l.stream != stream {
		return errStale
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := fn(d, l); err != nil {
		d.live.CompareAndSwap(l, nil)
		l.Close()
		return err
	}
	l.lease = time.Now()
	return nil
}
func (h *Hub) Prepare(ctx context.Context, id, stream string, audio []byte) (time.Duration, error) {
	if len(audio) == 0 || len(audio) > MaxBytes || stream == "" {
		return 0, ErrPlayback
	}
	var length time.Duration
	err := h.apply(ctx, id, "", func(d *device, l *link) error {
		r, err := l.exchange(ctx, Command{Op: "load", Level: int(d.level.Load())}, audio)
		if err != nil {
			return err
		}
		if r.Frames <= 1024 || r.Frames > MaxFrames {
			return ErrPlayback
		}
		length = time.Duration(r.Frames) * time.Second / 48000
		l.stream, l.epoch, l.clock = stream, time.Time{}, nil
		// Measure clocks in parallel during prepare. Once a Xiaomi receiver
		// has announced the first PTS we need only a single write to arm.
		return l.calibrate(ctx)
	})
	if err != nil && h.Standalone(id) {
		if errors.Is(err, ErrOffline) {
			return 0, errors.New("网络音箱已离线，请确认它与接收端在同一局域网")
		}
		if errors.Is(err, ErrPlayback) {
			return 0, errors.New("网络音箱未能开始播放，请确认设备未被占用、允许投放且无需配对码")
		}
	}
	return length, err
}
func (h *Hub) Start(ctx context.Context, id, stream string, epoch time.Time) error {
	if stream == "" || epoch.IsZero() {
		return ErrPlayback
	}
	return h.apply(ctx, id, stream, func(d *device, l *link) error {
		l.epoch = epoch
		return l.sync(ctx, d, int(d.level.Load()))
	})
}
func (h *Hub) Level(id, stream string) (int, bool) {
	d := h.get(id)
	if d == nil {
		return 0, false
	}
	if stream == "" {
		return int(d.level.Load()), d.live.Load() != nil
	}
	l := d.live.Load()
	if l == nil {
		return 0, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stream != stream || l.epoch.IsZero() || d.live.Load() != l {
		return 0, false
	}
	l.lease = time.Now()
	return int(d.level.Load()), true
}

// Idle only matches a new, connected renderer. Never take over a different
// playing stream in an attempt to repair an interrupted connection.
func (h *Hub) Idle(id string) bool {
	d := h.get(id)
	if d == nil {
		return false
	}
	l := d.live.Load()
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stream == "" && d.live.Load() == l
}

// Timing returns the latest renderer feedback. It contains neither the
// pairing key nor audio. A device-clock error is not acoustic latency.
func (h *Hub) Timing(id, stream string) (Reply, bool) {
	d := h.get(id)
	if d == nil || stream == "" {
		return Reply{}, false
	}
	l := d.live.Load()
	if l == nil {
		return Reply{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.feedback, l.stream == stream && l.feedback.OK && d.live.Load() == l
}
func (h *Hub) Volume(ctx context.Context, id, stream string, v int) error {
	if h != nil {
		h.mu.RLock()
		d := h.byID[id]
		fixed := d != nil && d.item.FixedVolume
		h.mu.RUnlock()
		if fixed {
			return errors.New("这台 DLNA 设备不支持远程调音量，请使用音箱的音量键")
		}
	}
	if v < 0 || v > 100 {
		return ErrPlayback
	}
	err := h.apply(ctx, id, stream, func(d *device, l *link) error {
		if !l.epoch.IsZero() && l.stream == stream {
			if err := l.sync(ctx, d, v); err != nil {
				return err
			}
		}
		d.level.Store(int32(v))
		return nil
	})
	if err == nil {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.save()
	}
	return err
}
func (h *Hub) Stop(id, stream string) {
	if stream == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = h.apply(ctx, id, stream, func(d *device, l *link) error {
		_, err := l.exchange(ctx, Command{Op: "stop"}, nil)
		l.stream, l.epoch, l.clock = "", time.Time{}, nil
		return err
	})
}
