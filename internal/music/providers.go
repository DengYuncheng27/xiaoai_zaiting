package music

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"zaiting/internal/diagnostic"
	"zaiting/internal/online"
)

// A Provider uses its own native IDs. Only Services crosses the boundary
// into the shared queue and transport. No credentials enter a song.
type Provider interface {
	Library
	Name() string
	Label() string
	Account() online.Account
	Resolve(context.Context, Song) (string, error)
}

// Reader is optional. Lyrics and public comments do not require login.
type Reader interface {
	Lyrics(context.Context, string) (online.Lyrics, error)
	Comments(context.Context, string, bool, int) (online.Discussion, error)
}

const NetEase = "netease"

// NoFullTrack preserves the skip/fallback signal while making it clear
// which platform actually answered. Never expose a vendor's raw message.
type NoFullTrack struct {
	Platform          string
	MayNeedMembership bool
}

func (e *NoFullTrack) Error() string {
	s := e.Platform + " 暂未提供这首歌的整曲"
	if e.MayNeedMembership {
		s += "，可能需要会员"
	}
	return s
}
func (*NoFullTrack) Unwrap() error { return online.ErrNoAudio }

var ErrProvider = errors.New("音乐平台不可用，请检查家庭设置")
var ErrBinding = errors.New("点歌时的音乐账号已断开或更换，请重新点歌")
var ErrID = errors.New("歌曲或歌单编号无效")
var qualified = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,23}$`)
var native = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,96}$`)

// Old saved rooms, browser queues and clients use bare NetEase integers.
// Keep that spelling canonical so the same recording never acquires two IDs.
func SplitID(key string) (provider, id string, err error) {
	p, id, ok := strings.Cut(key, ":")
	if !ok {
		n, e := strconv.ParseInt(key, 10, 64)
		if e != nil || n < 1 || strconv.FormatInt(n, 10) != key {
			return "", "", ErrID
		}
		return NetEase, key, nil
	}
	if p == NetEase || !qualified.MatchString(p) || !native.MatchString(id) {
		return "", "", ErrID
	}
	return p, id, nil
}
func PlatformLabel(key string) string {
	p, _, _ := SplitID(key)
	switch p {
	case NetEase:
		return "网易云音乐"
	case "qq":
		return "QQ 音乐"
	}
	return ""
}
func key(p, id string) string {
	if p == NetEase {
		return id
	}
	return p + ":" + id
}
func (a Household) Name() string            { return NetEase }
func (a Household) Label() string           { return "网易云音乐" }
func (a Household) Account() online.Account { return a.Cloud.Account() }
func (a Household) Resolve(ctx context.Context, song Song) (string, error) {
	return a.Cloud.Resolve(ctx, song)
}

type Services struct {
	providers []Provider // immutable after startup
	member    func(string) *Services
	mu        sync.Mutex
	preferred string
	ready     map[string]prepared
}
type prepared struct {
	url     string
	session int64
	until   time.Time
}
type Connection struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	online.Account
}

func NewServices(preferred string, ps ...Provider) *Services {
	s := &Services{providers: slices.Clone(ps), preferred: preferred, ready: make(map[string]prepared)}
	for i, p := range ps {
		if !qualified.MatchString(p.Name()) || slices.ContainsFunc(ps[:i], func(prior Provider) bool { return prior.Name() == p.Name() }) {
			panic("invalid music provider registration")
		}
	}
	return s
}

// SetMemberResolver installs the household's identity directory at startup.
// Each returned Services owns its providers, preferences and prepared URLs.
func (s *Services) SetMemberResolver(f func(string) *Services) { s.member = f }

func (s *Services) For(member string) *Services {
	if s.member == nil {
		return s
	}
	if personal := s.member(member); personal != nil {
		return personal
	}
	// Never fall back to a household subscription for an unknown identity.
	return NewServices("")
}
func (s *Services) Provider(id string) Provider {
	for _, p := range s.providers {
		if p.Name() == id {
			return p
		}
	}
	return nil
}
func (s *Services) Connections(admin bool) []Connection {
	out := make([]Connection, 0, len(s.providers))
	for _, p := range s.providers {
		a := p.Account()
		if !admin {
			a.Name = ""
		}
		out = append(out, Connection{p.Name(), p.Label(), a})
	}
	return out
}
func (s *Services) Prefer(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.preferred = id
}
func (s *Services) Preferred() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.preferred == "" {
		return NetEase
	}
	return s.preferred
}
func (s *Services) active() []Provider {
	first := s.Preferred()
	var active []Provider
	for _, p := range s.providers {
		if a := p.Account(); a.Linked && !a.Expired {
			if p.Name() == first {
				active = slices.Insert(active, 0, p)
			} else {
				active = append(active, p)
			}
		}
	}
	return active
}
func (s *Services) Default() string {
	if ps := s.active(); len(ps) > 0 {
		return ps[0].Name()
	}
	return ""
}

type selection struct {
	*Services
	requested string
}

func Select(lib Library, id string) Library {
	if all, ok := lib.(*Services); ok && id != "" {
		return selection{all, id}
	}
	if id != "" && id != NetEase {
		return unavailable{}
	}
	return lib
}

type unavailable struct{}

func (unavailable) Browse(context.Context, string, string, string) (Collection, error) {
	return Collection{}, ErrProvider
}

func (s *Services) Browse(ctx context.Context, member, source, q string) (Collection, error) {
	return selection{s, ""}.Browse(ctx, member, source, q)
}
func (s selection) Browse(ctx context.Context, member, source, q string) (Collection, error) {
	s.Services = s.For(member)
	id := s.requested
	if source == "song" || source == "playlist" {
		p, raw, err := SplitID(q)
		if err != nil || id != "" && p != id {
			return Collection{}, ErrID
		}
		id, q = p, raw
	}
	if id == "" {
		id = s.Default()
	}
	if id == "" {
		return Collection{}, online.ErrNotSigned
	}
	p := s.Provider(id)
	if p == nil {
		return Collection{}, ErrProvider
	}
	return browse(ctx, p, member, source, q)
}

func browse(ctx context.Context, p Provider, member, source, q string) (Collection, error) {
	a := p.Account()
	if !a.Linked || a.Expired {
		return Collection{}, notConnected(p)
	}
	c, err := p.Browse(ctx, member, source, q)
	if err != nil {
		return Collection{}, err
	}
	if now := p.Account(); !now.Linked || now.Expired || now.LinkedMS != a.LinkedMS {
		return Collection{}, ErrBinding
	}
	c.Songs = slices.Clone(c.Songs)
	c.Lists = slices.Clone(c.Lists)
	for i, item := range c.Songs {
		c.Songs[i].ID = key(p.Name(), item.ID)
		c.Songs[i].Source = p.Name()
		c.Songs[i].LinkedMS = a.LinkedMS
	}
	for i, l := range c.Lists {
		c.Lists[i].ID = key(p.Name(), l.ID)
	}
	return c, nil
}
func notConnected(p Provider) error {
	if p.Name() == NetEase {
		return online.ErrNotSigned
	}
	return errors.New("请管理员在家庭设置中连接" + p.Label())
}
func (s *Services) Lookup(ctx context.Context, member, title, artist string) (Song, error) {
	return selection{s, ""}.Lookup(ctx, member, title, artist)
}

// Web text requests keep an explicit platform pinned. The Xiaomi listener
// uses VoiceSong to treat that platform as a preference for a recording.
func (s selection) Lookup(ctx context.Context, member, title, artist string) (Song, error) {
	s.Services = s.For(member)
	ps := s.active()
	if s.requested != "" {
		p := s.Provider(s.requested)
		if p == nil {
			return Song{}, ErrProvider
		}
		ps = []Provider{p}
	}
	if len(ps) == 0 {
		return Song{}, online.ErrNotSigned
	}
	var best error
	for i, p := range ps {
		if ctx.Err() != nil {
			return Song{}, ctx.Err()
		}
		if i > 0 {
			diagnostic.Warn(ctx, "改查"+p.Label())
		}
		scoped := selection{s.Services, p.Name()}
		song, err := lookup(ctx, scoped, member, title, artist, p.Label())
		if err == nil && len(ps) > 1 {
			// Check for a full track before changing a room. Reuse this one URL
			// briefly, keyed by the current login, never in a persisted queue.
			diagnostic.Start(ctx, "music", "确认整曲权限", p.Label())
			err = s.prime(ctx, p, song)
		}
		if err == nil {
			return song, nil
		}
		if best == nil || errors.Is(best, ErrNoMatch) {
			best = err
		}
		diagnostic.Warn(ctx, p.Label()+" · "+safeReason(err))
	}
	return Song{}, best
}
func safeReason(err error) string {
	switch {
	case errors.Is(err, ErrNoMatch):
		return "未匹配到歌曲"
	case errors.Is(err, online.ErrTrial):
		return "仅有试听"
	case errors.Is(err, online.ErrNoAudio), errors.Is(err, online.ErrRestricted):
		return "没有可用整曲"
	default:
		return "暂时无法查询"
	}
}

func (s *Services) prime(ctx context.Context, p Provider, song Song) error {
	stamp := p.Account().LinkedMS
	// A new request must not extend a ticket left by a previous booking.
	raw, err := s.resolve(ctx, song, song.LinkedMS, false)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, v := range s.ready {
		if time.Now().After(v.until) {
			delete(s.ready, id)
		}
	}
	if len(s.ready) < 12 {
		s.ready[song.ID] = prepared{raw, stamp, time.Now().Add(20 * time.Second)}
	}
	return nil
}
func (s *Services) Resolve(ctx context.Context, song Song) (string, error) {
	return s.ResolveBound(ctx, song, 0)
}

// ResolveBound checks the queue's saved login generation before consulting
// preflight tickets. Older queues carry zero and still use their owner.
func (s *Services) ResolveBound(ctx context.Context, song Song, linkedMS int64) (string, error) {
	return s.resolve(ctx, song, linkedMS, true)
}

func (s *Services) resolve(ctx context.Context, song Song, linkedMS int64, usePrepared bool) (string, error) {
	id, raw, err := SplitID(song.ID)
	if err != nil || song.Source != "" && song.Source != id {
		return "", ErrID
	}
	p := s.Provider(id)
	if p == nil {
		return "", ErrProvider
	}
	a := p.Account()
	if linkedMS != 0 && (!a.Linked || a.Expired || a.LinkedMS != linkedMS) {
		return "", ErrBinding
	}
	if !a.Linked || a.Expired {
		return "", notConnected(p)
	}
	s.mu.Lock()
	ready := s.ready[song.ID]
	delete(s.ready, song.ID)
	s.mu.Unlock()
	if usePrepared && ready.url != "" && ready.session == a.LinkedMS && time.Now().Before(ready.until) {
		return ready.url, nil
	}
	song.ID = raw
	u, err := p.Resolve(ctx, song)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(u) == "" {
		return "", online.ErrNoAudio
	}
	if now := p.Account(); !now.Linked || now.Expired || a.LinkedMS != now.LinkedMS {
		return "", notConnected(p)
	}
	return u, nil
}

// CheckBinding also guards playback paths which may reuse buffered audio.
func CheckBinding(lib Library, owner, platform string, linkedMS int64) error {
	services, ok := lib.(*Services)
	if !ok || linkedMS == 0 {
		return nil
	}
	services = services.For(owner)
	if platform == "" {
		platform = services.Default()
	}
	p := services.Provider(platform)
	if p == nil {
		return ErrBinding
	}
	if a := p.Account(); !a.Linked || a.Expired || a.LinkedMS != linkedMS {
		return ErrBinding
	}
	return nil
}
