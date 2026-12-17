package media

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"zaiting/internal/diagnostic"
	"zaiting/internal/music"
	"zaiting/internal/output"
	"zaiting/internal/player"
)

// MiPlay connects only to an explicitly configured local sender. No client can
// supply a destination address, account credential or third-party audio URL.
type MiPlay struct {
	base, token string
	http        *http.Client
	Outputs     *output.Hub
}

var (
	errNoReceiver = errors.New("妙播未连接音箱")
	ErrBridge     = errors.New("无法连接全屋播放发送端，请检查主机上的妙播服务")
	ErrDiscovery  = errors.New("妙播发送端无法查找音箱，请检查主机的局域网权限和网络连接")
	ErrGroup      = errors.New("未找到所选音箱，请确认它们在线且支持妙播")
	ErrConnect    = errors.New("音箱没有全部连接成功，请检查妙播连接后重试")
	ErrSession    = errors.New("全屋播放已断开，请重新播放")
)

func NewMiPlay(base, token string) (*MiPlay, error) {
	u, err := url.Parse(base)
	hosts := []string{"127.0.0.1", "localhost", "host.docker.internal", "::1"}
	if err != nil || u.Scheme != "http" || !slices.Contains(hosts, u.Hostname()) || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" && u.Path != "/" ||
		len(token) < 32 || strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, errors.New("全屋播放需要本机发送端地址和至少 32 位的访问密钥")
	}
	return &MiPlay{base: "http://" + u.Host + "/v1/", token: token, http: &http.Client{
		Timeout:       26 * time.Second,
		Transport:     &http.Transport{MaxIdleConnsPerHost: 2, IdleConnTimeout: 45 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

type castState struct {
	StartInUS *int64            `json:"startInUs"`
	Devices   []string          `json:"devices"`
	Members   []string          `json:"members"`
	Levels    map[string]int    `json:"levels"`
	Frames    map[string]uint64 `json:"frames"`
	Elapsed   int64             `json:"elapsed"`
	Paused    bool              `json:"paused"`
	Done      bool              `json:"done"`
}
type castRequest struct {
	cmd, stream, member string
	members             []string
	data                io.Reader
	length              int64
	volume              int
}

func (b *MiPlay) call(ctx context.Context, q castRequest) (castState, error) {
	var result castState
	if b == nil || b.http == nil {
		return result, ErrBridge
	}
	method := http.MethodPost
	if q.cmd == "ready" || q.cmd == "devices" || q.cmd == "status" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, b.base+q.cmd, q.data)
	if err != nil {
		return result, ErrBridge
	}
	req.Header.Set("Authorization", "Bearer "+b.token)
	req.Header.Set("X-Stream", q.stream)
	if q.cmd == "play" || q.cmd == "members" {
		req.Header.Set("X-Members", strings.Join(q.members, ","))
	}
	if q.cmd == "play" {
		req.ContentLength = q.length
		req.Header.Set("Content-Type", "audio/mpeg")
	}
	if q.cmd == "volume" {
		req.Header.Set("X-Volume", strconv.Itoa(q.volume))
		req.Header.Set("X-Member", q.member)
	}
	rsp, err := b.http.Do(req)
	if err != nil {
		return result, ErrBridge
	}
	defer rsp.Body.Close()
	switch rsp.StatusCode {
	case 403:
		return result, errors.New("妙播发送端密钥不匹配，请重新连接")
	case 503:
		return result, ErrDiscovery
	case 404:
		return result, ErrSession
	case 409:
		return result, ErrGroup
	case 424:
		return result, errNoReceiver
	case 422:
		return result, errors.New("音频转换失败，请检查妙播发送端的 FFmpeg")
	case 502:
		return result, ErrConnect
	case 200:
		if err = json.NewDecoder(io.LimitReader(rsp.Body, 16<<10)).Decode(&result); err == nil {
			return result, nil
		}
	}
	return result, ErrBridge
}
func (b *MiPlay) HasSender() bool { return b != nil && b.http != nil }
func (b *MiPlay) Devices(ctx context.Context) ([]string, error) {
	s, err := b.call(ctx, castRequest{cmd: "devices"})
	if err == nil && s.Devices == nil {
		return nil, ErrBridge
	}
	return s.Devices, err
}

// Group implements one player.Device for one queue and one playback clock.
// Room serializes commands. UI readers only need the independent level snapshot.
type Group struct {
	bridge  *MiPlay
	resolve Resolve
	members []string
	stream  string
	mixed   *mixed
	offset  int64
	mu      sync.Mutex
	levels  map[string]int
}

func (b *MiPlay) Group(members []string, resolve Resolve) *Group {
	return &Group{bridge: b, resolve: resolve, members: slices.Clone(members)}
}
func (g *Group) Levels() map[string]int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return maps.Clone(g.levels)
}

// ChangeMembers runs with the application's routing lock held. The stream,
// offset and audio source stay in place, including when only one speaker is
// left. A paused group will use the new list on its next Push.
func (g *Group) ChangeMembers(ctx context.Context, members []string) error {
	if len(members) == 0 || len(members) > 8 {
		return player.ErrInvalid
	}
	for i, id := range members {
		if id == "" || strings.Contains(id, ",") || slices.Contains(members[:i], id) {
			return player.ErrInvalid
		}
	}
	if g.stream == "" {
		g.members = slices.Clone(members)
		g.mu.Lock()
		maps.DeleteFunc(g.levels, func(id string, _ int) bool { return !slices.Contains(members, id) })
		g.mu.Unlock()
		return nil
	}
	s, err := g.control(ctx, castRequest{cmd: "members", stream: g.stream, members: members})
	if errors.Is(err, ErrBridge) || errors.Is(err, ErrConnect) {
		// A lost response can follow a successful change. Check that exact
		// stream before reporting failure or resuming independent speakers.
		check, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		current, e := g.control(check, castRequest{cmd: "status", stream: g.stream})
		if e == nil && sameMembers(members, current.Members) {
			s, err = current, nil
		}
	}
	if errors.Is(err, ErrSession) {
		return errors.New("当前发送端无法更新音箱，请检查发送端版本和播放状态")
	}
	if err != nil {
		return err
	}
	if !sameMembers(members, s.Members) {
		return ErrConnect
	}
	g.members = slices.Clone(members)
	g.update(s)
	return nil
}

func sameMembers(want, got []string) bool {
	if len(want) != len(got) {
		return false
	}
	for _, id := range want {
		if !slices.Contains(got, id) {
			return false
		}
	}
	return true
}

func (g *Group) update(s castState) int {
	levels := map[string]int{}
	for _, id := range g.members {
		if v, ok := s.Levels[id]; ok && v >= -1 && v <= 100 && s.Frames[id] > 0 {
			levels[id] = v
		}
	}
	g.mu.Lock()
	g.levels = levels
	g.mu.Unlock()
	return MeanLevel(levels)
}

// MeanLevel ignores receivers that have not reported their volume yet.
func MeanLevel(levels map[string]int) int {
	total, n := 0, 0
	for _, v := range levels {
		if v >= 0 {
			total += v
			n++
		}
	}
	if n == 0 {
		return -1
	}
	return (total + n/2) / n
}
func (g *Group) Push(ctx context.Context, it player.Item, ms int64, _ bool) (player.Delivery, error) {
	diagnostic.Start(ctx, "music", "准备局域网音频", music.PlatformLabel(it.Song.ID))
	failed := player.Delivery{Volume: -1, SourceFailed: true}
	raw, err := g.resolve(ctx, it)
	if err != nil {
		return failed, err
	}
	clip, err := Open(ctx, raw)
	if err != nil {
		return failed, err
	}
	defer clip.Close()
	return g.send(ctx, clip, ms)
}
func (g *Group) send(ctx context.Context, clip *Clip, ms int64) (player.Delivery, error) {
	start, offset, err := clip.Position(ctx, ms)
	if err != nil {
		return player.Delivery{Volume: -1, SourceFailed: true}, err
	}
	n := int64(len(clip.data)) - start
	var token [16]byte
	if _, err = rand.Read(token[:]); err != nil {
		return player.Delivery{}, err
	}
	key := hex.EncodeToString(token[:])
	diagnostic.Start(ctx, "send", "准备播放音频", "按设备对齐播放时间")
	var s castState
	if g.bridge.Outputs != nil {
		data, e := clip.prefix(ctx, len(clip.data))
		if e != nil {
			return player.Delivery{Volume: -1, SourceFailed: true}, e
		}
		s, err = g.playMixed(ctx, key, data[start:])
	} else {
		s, err = g.bridge.call(ctx, castRequest{cmd: "play", stream: key, members: g.members, data: io.NewSectionReader(reader{ctx, clip}, start, n), length: n})
	}
	if err != nil {
		// A lost POST response may hide a successful takeover. A scoped stop
		// cannot stop a different (earlier or later) track.
		if errors.Is(err, ErrBridge) || errors.Is(err, ErrConnect) || didReplace(err) {
			g.stop(key)
			return player.Delivery{Interrupted: true}, err
		}
		return player.Delivery{}, err
	}
	diagnostic.Start(ctx, "output", "确认播放设备", strconv.Itoa(len(g.members))+" 台设备")
	for _, id := range g.members {
		if g.stream != "" && len(g.members) > 1 && g.bridge.Outputs.Has(id) && s.Frames[id] == 0 {
			if _, online := g.bridge.Outputs.Level(id, ""); !online {
				continue
			}
		}
		if v, ok := s.Levels[id]; !ok || v < -1 || v > 100 || s.Frames[id] == 0 {
			g.stop(key)
			return player.Delivery{Interrupted: true}, ErrConnect
		}
	}
	g.stream, g.offset = key, offset
	return player.Delivery{Volume: g.update(s), Offset: offset}, nil
}
func (g *Group) Report(ctx context.Context) (player.Feedback, error) {
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	s, err := g.control(c, castRequest{cmd: "status", stream: g.stream})
	if err != nil {
		return player.Feedback{}, err
	}
	v := g.update(s)
	if len(g.Levels()) == 0 || s.Elapsed < 0 {
		return player.Feedback{}, ErrConnect
	}
	return player.Feedback{Playing: !s.Done && !s.Paused, Paused: s.Paused, Finished: s.Done, Position: g.offset + s.Elapsed, Volume: v}, nil
}
func (g *Group) Volume(ctx context.Context, v int) error { return g.MemberVolume(ctx, "", v) }
func (g *Group) MemberVolume(ctx context.Context, id string, v int) error {
	if g.stream == "" && len(g.members) == 1 && g.bridge.Outputs.Has(g.members[0]) && (id == "" || id == g.members[0]) && v >= 0 && v <= 100 {
		return g.bridge.Outputs.Volume(ctx, g.members[0], "", v)
	}
	if g.stream == "" {
		return errors.New("全屋播放开始后可以调节音量")
	}
	if (id != "" && !slices.Contains(g.members, id)) || v < 0 || v > 100 {
		return player.ErrInvalid
	}
	s, err := g.control(ctx, castRequest{cmd: "volume", stream: g.stream, volume: v, member: id})
	if err == nil {
		g.update(s)
	}
	return err
}
func (g *Group) Pause(ctx context.Context) error {
	if g.stream == "" {
		return nil
	}
	_, err := g.control(ctx, castRequest{cmd: "stop", stream: g.stream})
	if err != nil && !errors.Is(err, ErrSession) {
		return err
	}
	g.stream = ""
	return nil
}
func (g *Group) stop(key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_, _ = g.control(ctx, castRequest{cmd: "stop", stream: key})
}
func (g *Group) Release() {
	if g.stream != "" {
		g.stop(g.stream)
		if g.mixed != nil {
			g.mixed.stopPC(g.mixed.pcs)
			g.mixed = nil
		}
		g.stream = ""
	}
}
