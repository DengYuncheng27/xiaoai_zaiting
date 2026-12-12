package player

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"zaiting/internal/diagnostic"
	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/store"
)

type Device interface {
	Push(context.Context, Item, int64, bool) (Delivery, error)
	Pause(context.Context) error
	Volume(context.Context, int) error
	Report(context.Context) (Feedback, error)
	Release()
}
type Delivery struct {
	Interrupted      bool // a failed hand-off can already have silenced the old track
	Offset, Duration int64
	Volume           int
}
type Feedback struct {
	Playing, Paused, Foreign bool
	// Finished is an explicit end from a sender that owns the audio clock.
	Finished bool
	Sent     bool // the complete audio response, including a seek suffix, has been sent
	Position int64
	Volume   int
}

type Snapshot struct {
	Queue    Queue  `json:"queue"`
	Position int64  `json:"position"`
	Volume   int    `json:"volume"`
	Revision uint64 `json:"revision"`
	Ended    bool   `json:"ended"`
}
type Status struct {
	Mode        string `json:"mode"`
	Cycles      bool   `json:"cycles,omitempty"`
	Current     Item   `json:"current"`
	Playing     bool   `json:"playing"`
	Ended       bool   `json:"ended"`
	Position    int64  `json:"position"`
	Volume      int    `json:"volume"`
	Busy        string `json:"busy,omitempty"`
	Problem     string `json:"problem,omitempty"`
	Revision    uint64 `json:"revision"`
	Next        int    `json:"next"`
	Estimated   bool   `json:"estimated,omitempty"`
	HasPrevious bool   `json:"hasPrevious"`
	DailyAfter  bool   `json:"dailyAfter"`
	Finish      bool   `json:"finish"`
}
type Room struct {
	log        diagnostic.Log
	localClock bool
	lib        music.Library
	device     Device // nil is a silent timeline
	path       string
	now        func() time.Time
	// Only op may perform I/O or mutate playback. mu never spans network I/O,
	// so status and other rooms stay available during a slow hand-off.
	commands      sync.Mutex
	op            sync.Mutex
	recent        []Item
	mu            sync.RWMutex
	snap          Snapshot
	since         time.Time
	busy, problem string
	lastSave      time.Time
	lastReport    time.Time
	endSince      time.Time
	missed, quiet int
	// Only the most recently confirmed direct request may be corrected.
	// These two fields are transient, guarded by op. No speech is stored.
	requestAt     time.Time
	beforeRequest []Item
}

type persisted struct {
	Snapshot
	Recent []Item `json:"recent,omitempty"`
}

func Open(lib music.Library, device Device, path string) (*Room, error) {
	r := &Room{lib: lib, device: device, path: path, now: time.Now}
	r.snap.Volume = -1
	if device == nil {
		r.snap.Volume = 32
	}
	data := persisted{Snapshot: r.snap}
	if err := store.Load(path, &data); err != nil {
		return nil, err
	}
	r.snap = data.Snapshot
	r.snap.Queue.restoreBase()
	r.snap.Queue.restoreRequests()
	r.recent = data.Recent
	// A recovered session always waits for explicit resume.
	return r, nil
}

// OpenOutput persists the individual queue, but can read a local playback
// clock frequently without polling a third-party speaker service.
func OpenOutput(lib music.Library, device Device, path string) (*Room, error) {
	r, err := Open(lib, device, path)
	if err == nil {
		r.localClock = true
	}
	return r, err
}

func (r *Room) position() int64 {
	p := r.snap.Position
	if !r.since.IsZero() {
		p += max(0, r.now().Sub(r.since).Milliseconds())
	}
	if d := r.snap.Queue.Current.Song.DurationMS; d > 0 {
		p = min(p, d)
	}
	return p
}
func (r *Room) Status() Status {
	r.mu.RLock()
	defer r.mu.RUnlock()
	q := r.snap.Queue
	return Status{Mode: q.mode(), Cycles: q.cycling(), Estimated: r.device != nil && !q.Empty(), Current: q.Current, Playing: !r.since.IsZero(), Ended: r.snap.Ended, Position: r.position(), Volume: r.snap.Volume, Busy: r.busy, Problem: r.problem, Revision: r.snap.Revision, Next: len(q.Next), HasPrevious: q.hasPrevious(), DailyAfter: q.DailyFor != "", Finish: q.Finish}
}
func (r *Room) Snapshot() Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s := r.snap
	s.Position = r.position()
	s.Queue = s.Queue.clone()
	return s
}

// Shared makes a temporary player. A group never consumes or overwrites a
// member's personal queue, even when switching modes or editing requests.
func Shared(lib music.Library, device Device, seed Snapshot) *Room {
	seed.Queue = seed.Queue.clone()
	if device != nil {
		seed.Volume = -1
	}
	return &Room{lib: lib, device: device, now: time.Now, snap: seed, localClock: true}
}
func (r *Room) Recent(member string) []music.Song {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := []music.Song{}
	for _, it := range r.recent {
		if it.Owner == member {
			out = append(out, it.Song)
		}
	}
	return out
}

const correctionWindow = 15 * time.Second

// Use the previous immutable slice for a correction. This also restores a
// legitimate older occurrence of the misheard song at its original position.
func (r *Room) listened(it Item, kind string, correcting bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	prior := r.recent
	if correcting {
		prior = r.beforeRequest
	}
	switch kind {
	case "play", "only":
		r.requestAt, r.beforeRequest = r.now(), prior
	case "seek", "resume":
		// Neither action starts a new correction window.
	default:
		r.requestAt, r.beforeRequest = time.Time{}, nil
	}
	filtered := []Item{it}
	count := 1
	for _, past := range prior {
		if past.Owner == it.Owner {
			if past.Song.ID == it.Song.ID || count >= maxHistory {
				continue
			}
			count++
		}
		filtered = append(filtered, past)
	}
	r.recent = filtered
}

func Message(err error) string {
	if err == nil {
		return ""
	}
	var u *url.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "连接超时，请稍后重试"
	case errors.As(err, &u):
		return "音乐服务暂时无法连接，请检查网络"
	case errors.Is(err, online.ErrRestricted):
		return online.ErrRestricted.Error()
	case errors.Is(err, online.ErrNoAudio):
		return online.ErrNoAudio.Error()
	}
	if strings.Contains(err.Error(), "://") || len(err.Error()) > 220 {
		return "操作没有完成，请稍后重试"
	}
	return err.Error()
}
func (r *Room) Notice(s string)       { r.mu.Lock(); r.problem = s; r.mu.Unlock() }
func (r *Room) working(action string) { r.mu.Lock(); r.busy = action; r.problem = ""; r.mu.Unlock() }
func (r *Room) persist() {
	if err := store.Save(r.path, persisted{Snapshot: r.Snapshot(), Recent: r.recent}); err != nil {
		r.Notice("进度无法保存，请检查数据目录的写入权限")
		return
	}
	r.lastSave = r.now()
}
func (r *Room) Save() { r.op.Lock(); defer r.op.Unlock(); r.persist() }
func (r *Room) put(s Snapshot, playing bool) {
	r.mu.Lock()
	r.snap = s
	r.endSince = time.Time{}
	r.since = time.Time{}
	if playing {
		r.since = r.now()
	}
	r.mu.Unlock()
	r.persist()
}
func (r *Room) complete(err error) {
	r.mu.Lock()
	r.busy = ""
	if err != nil {
		r.problem = Message(err)
	}
	r.mu.Unlock()
}

func (r *Room) Do(ctx context.Context, member string, a Action) error {
	origin := "网页"
	if a.Kind == "speak" {
		origin = "文字点歌"
	}
	return r.perform(ctx, member, a, origin, 0)
}
func (r *Room) perform(ctx context.Context, member string, a Action, origin string, lag int64) (err error) {
	at := r.now()
	if origin == "小爱语音" {
		// The listener polls Xiaomi. Count from the detected request rather
		// than the end of polling, searching or fetching the recording.
		at = at.Add(-time.Duration(min(max(lag, 0), 12500)) * time.Millisecond)
	}
	if !r.commands.TryLock() {
		return ErrBusy
	}
	defer r.commands.Unlock()
	// A short status poll should never reject a human command.
	r.op.Lock()
	defer r.op.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r.working(a.Kind)
	ctx = r.startTrace(ctx, member, origin, a)
	defer func() { diagnostic.End(ctx, Message(err)); r.complete(err) }()
	if origin == "小爱语音" {
		diagnostic.Note(ctx, "从小米识别到收到指令约 "+time.Duration(max(lag, 0)*int64(time.Millisecond)).String())
	}
	if a.Kind == "speak" {
		diagnostic.Start(ctx, "input", "解析点歌指令", "")
		if a, err = Interpret(a.Query); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.apply(ctx, member, a, at)
}

func (r *Room) apply(ctx context.Context, member string, a Action, at time.Time) error {
	s := r.Snapshot()
	q := &s.Queue
	playing := !r.since.IsZero()
	if a.Revision != 0 && a.Revision != s.Revision {
		return ErrChanged
	}
	if q.Empty() && !slices.Contains([]string{"play", "start", "enqueue", "only", "volume", "mode"}, a.Kind) {
		return ErrNoSong
	}
	changed := true
	correcting := false
	switch a.Kind {
	case "mode":
		if err := q.setMode(a.Query); err != nil {
			return err
		}
		diagnostic.Start(ctx, "input", "切换播放模式", modeNames[a.Query])
		s.Revision++
		r.put(s, playing)
		return nil
	case "start":
		if !slices.Contains([]string{"daily", "liked", "playlist", "artist", "named"}, a.Source) {
			return ErrInvalid
		}
		diagnostic.Start(ctx, "music", "读取网易云曲目", listNames[a.Source])
		c, err := r.lib.Browse(ctx, member, a.Source, a.Query)
		if err != nil {
			return err
		}
		if len(c.Songs) == 0 {
			return online.ErrEmpty
		}
		index, e := q.startIndex(a, len(c.Songs))
		if e != nil {
			return e
		}
		if err = q.replace(c, member, index); err != nil {
			return err
		}
	case "play", "enqueue", "only":
		var song music.Song
		if a.Source == "request" {
			var err error
			song, err = music.Lookup(ctx, r.lib, member, a.Query, a.Artist)
			if err != nil {
				return err
			}
		} else {
			diagnostic.Start(ctx, "music", "读取歌曲详情", "网易云音乐")
			c, err := r.lib.Browse(ctx, member, "song", a.Query)
			if err != nil {
				return err
			}
			if len(c.Songs) == 0 {
				return music.ErrNoMatch
			}
			song = c.Songs[0]
		}
		diagnostic.Song(ctx, song.Title, song.Artist)
		if s.Ended && a.Kind == "enqueue" {
			a.Kind = "play"
		}
		diagnostic.Start(ctx, "input", "更新播放队列", labels[a.Kind])
		elapsed := at.Sub(r.requestAt)
		correcting = a.Kind != "enqueue" && !s.Ended && q.Current.Inserted && q.Current.Owner == member && !r.requestAt.IsZero() && elapsed >= 0 && elapsed <= correctionWindow
		if !q.insert(Item{Song: song, Owner: member}, a.Kind, correcting) {
			s.Revision++
			s.Position = r.Status().Position
			r.put(s, playing)
			return nil
		}
	case "next":
		if err := r.advance(ctx, q); err != nil {
			return err
		}
	case "previous":
		if err := q.back(); err != nil {
			return err
		}
	case "jump", "remove":
		if a.Value < 0 || a.Value >= int64(len(q.Next)) || a.Revision == 0 {
			return ErrChanged
		}
		index := int(a.Value)
		if a.Kind == "remove" {
			q.remove(index)
			s.Revision++
			r.put(s, playing)
			return nil
		}
		for range index + 1 {
			_ = q.forward()
		}
	case "finish":
		q.Finish = a.Value != 0
		s.Revision++
		r.put(s, playing)
		return nil
	case "pause", "stop":
		diagnostic.Start(ctx, "output", "暂停播放", "")
		if playing && r.device != nil {
			if err := r.device.Pause(ctx); err != nil {
				return err
			}
			r.device.Release()
		}
		s.Position = r.Status().Position
		if a.Kind == "stop" {
			s.Position = 0
			s.Ended = false
		}
		r.put(s, false)
		return nil
	case "volume":
		diagnostic.Start(ctx, "output", "调节音量", "")
		if a.Value < 0 || a.Value > 100 {
			return ErrInvalid
		}
		if a.Source != "" {
			group, ok := r.device.(interface {
				MemberVolume(context.Context, string, int) error
			})
			if !ok {
				return ErrInvalid
			}
			return group.MemberVolume(ctx, a.Source, int(a.Value))
		}
		if r.device != nil {
			if err := r.device.Volume(ctx, int(a.Value)); err != nil {
				return err
			}
		}
		s.Position = r.Status().Position
		s.Volume = int(a.Value)
		r.put(s, playing)
		return nil
	case "seek":
		diagnostic.Start(ctx, "input", "检查跳转位置", "")
		if a.Value < 0 || a.Value >= q.Current.Song.DurationMS {
			return ErrInvalid
		}
		s.Position = a.Value
		s.Ended = false
		if !playing {
			r.put(s, false)
			return nil
		}
		changed = false
	case "resume":
		if playing {
			return nil
		}
		if s.Ended || (q.Current.Song.DurationMS > 0 && s.Position >= q.Current.Song.DurationMS) {
			s.Position = 0
		}
		changed = false
	default:
		return ErrInvalid
	}
	if changed {
		s.Position = 0
		s.Revision++
	}
	s.Ended = false
	return r.play(ctx, s, playing, a.Kind, correcting)
}
func (r *Room) advance(ctx context.Context, q *Queue) error {
	q.nextRound()
	if len(q.Next) == 0 && q.DailyFor != "" {
		diagnostic.Start(ctx, "music", "衔接每日推荐", "单曲结束后自动续播")
		c, err := r.lib.Browse(ctx, q.DailyFor, "daily", "")
		if err != nil {
			return err
		}
		if err = q.fillDaily(c); err != nil {
			return err
		}
	}
	return q.forward()
}
func (r *Room) play(ctx context.Context, s Snapshot, replace bool, kind string, correcting bool) error {
	canSkip := kind == "start" || kind == "next"
	diagnostic.Song(ctx, s.Queue.Current.Song.Title, s.Queue.Current.Song.Artist)
	if r.device == nil {
		diagnostic.Start(ctx, "output", "模拟播放", "静音演示，未连接音箱")
	}
	if r.device != nil {
		for attempt := 0; ; attempt++ {
			diagnostic.Song(ctx, s.Queue.Current.Song.Title, s.Queue.Current.Song.Artist)
			delivery, err := r.device.Push(ctx, s.Queue.Current, s.Position, replace)
			if err == nil {
				s.Position = delivery.Offset
				if delivery.Volume >= 0 {
					s.Volume = delivery.Volume
				}
				if delivery.Duration > 0 {
					s.Queue.Current.Song.DurationMS = delivery.Duration
				}
				break
			}
			if delivery.Interrupted {
				previous := r.Snapshot()
				r.device.Release()
				r.put(previous, false)
				return err
			}
			unavailable := errors.Is(err, online.ErrRestricted) || errors.Is(err, online.ErrTrial) || errors.Is(err, online.ErrNoAudio)
			if !canSkip || !unavailable || attempt >= 4 || len(s.Queue.Next) == 0 {
				return err
			}
			diagnostic.Warn(ctx, "跳过不可播曲目 · "+Message(err))
			s.Queue.Current = s.Queue.Next[0]
			s.Queue.Next = s.Queue.Next[1:]
			s.Position = 0
		}
	}
	r.missed = 0
	r.quiet = 0
	r.lastReport = r.now()
	if correcting {
		diagnostic.Note(ctx, "已纠正刚才的临时点歌，保留原清单和预约")
	}
	r.listened(s.Queue.Current, kind, correcting)
	r.put(s, true)
	return nil
}
