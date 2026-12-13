package media

import (
	"context"
	"errors"
	"strings"
	"time"
	"zaiting/internal/diagnostic"
	"zaiting/internal/music"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

type Xiaomi interface {
	PlayURL(context.Context, string, string, string) error
	PlayStatus(context.Context, string) (xiaomi.PlayStatus, error)
	PlayerOp(context.Context, string, string) error
	SetVolume(context.Context, string, int) error
}
type Resolve func(context.Context, player.Item) (string, error)
type Speaker struct {
	mi                  Xiaomi
	hub                 *Hub
	resolve             Resolve
	id, model           string
	active              *Lease
	current             player.Item
	offset              int64
	open                func(context.Context, string) (*Clip, error)
	retryDelay, timeout time.Duration
	panelPlaying        bool // the screen has shown playback on this lease
	panelPaused         bool // don't discard a screen pause on a missing status
}

func New(mi Xiaomi, h *Hub, resolve Resolve, id, model string) *Speaker {
	return &Speaker{mi: mi, hub: h, resolve: resolve, id: id, model: model, open: Open, retryDelay: 1200 * time.Millisecond, timeout: 8 * time.Second}
}

var (
	ErrMi         = errors.New("小米服务暂时无法连接，请检查音箱是否在线")
	ErrNotFetched = errors.New("音箱没有读取音频，请确认能从音箱访问 Mac mini 的内网地址")
	ErrNotPlaying = errors.New("音箱取到了音频，但还没确认播放。请重试")
	ErrForeign    = errors.New("音箱已在播放其他内容，已暂停本次操作")
)

func (s *Speaker) foreign(p xiaomi.PlayStatus) bool {
	return (p.Playing() || p.Status == xiaomi.PlayPaused) && xiaomi.UsesMusicAPI(s.model) && p.AudioID != "" && p.AudioID != xiaomi.OurAudioID
}
func (s *Speaker) Pause(ctx context.Context) error {
	p, err := s.mi.PlayStatus(ctx, s.id)
	if err == nil && s.foreign(p) {
		return ErrForeign
	}
	if pauseErr := s.sendPause(ctx); pauseErr != nil && (err != nil || p.Status != xiaomi.PlayPaused) {
		return pauseErr
	}
	return nil
}
func (s *Speaker) sendPause(ctx context.Context) error {
	if err := s.mi.PlayerOp(ctx, s.id, "pause"); err != nil {
		return ErrMi
	}
	return nil
}
func (s *Speaker) Volume(ctx context.Context, v int) error {
	if err := s.mi.SetVolume(ctx, s.id, v); err != nil {
		return ErrMi
	}
	return nil
}
func (s *Speaker) Report(ctx context.Context) (player.Feedback, error) {
	p, err := s.status(ctx, false)
	if err != nil {
		return player.Feedback{}, ErrMi
	}
	pos := p.Position
	// A playing stream at zero has not reported any elapsed audio yet.
	// Adding the seek offset would make every such poll a positive sample,
	// repeatedly rewinding the room clock to the start of the new stream.
	// A pause at the first frame, on the other hand, has a valid position.
	if pos == 0 && p.Playing() && s.offset > 0 {
		pos = -1
	} else if pos >= 0 {
		pos += s.offset
	}
	report := player.Feedback{
		Playing: p.Playing(), Paused: p.Status == xiaomi.PlayPaused, Foreign: s.foreign(p),
		Padded: s.active != nil && len(s.active.tail) > 0, PanelPaused: s.panelPaused,
		Sent: s.active != nil && s.active.fullySent(), Volume: p.Volume, Position: pos,
	}
	if report.Sent && s.active.duration != nil {
		report.AudioMS = s.active.duration()
	}
	return report, nil
}
func (s *Speaker) Release() {
	if s.active != nil {
		s.active.Drop()
		s.active.clip.Close()
	}
	s.active = nil
	s.panelPlaying = false
	s.panelPaused = false
	s.current = player.Item{}
	s.offset = 0
}

// Some QH2P firmwares acknowledge a replacement but never request its URL.
// Only interrupt a confirmed stream of our own, and only retry once.
func (s *Speaker) retry(ctx context.Context, l *Lease) error {
	select {
	case <-ctx.Done():
		return ErrNotFetched
	case <-l.Fetched:
		return nil
	case <-time.After(s.retryDelay):
	}
	p, err := s.mi.PlayStatus(ctx, s.id)
	select {
	case <-l.Fetched:
		return nil
	default:
	}
	if err != nil {
		return ErrMi
	}
	if s.foreign(p) {
		return ErrForeign
	}
	// QH2P can return only status and volume. A previously fetched lease
	// from this room establishes ownership when there is no audio_id.
	// A positive foreign ID above always wins over that evidence.
	if !p.Playing() || s.active == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ErrNotFetched
	}
	select {
	case <-s.active.Fetched:
	default:
		return nil
	}
	diagnostic.Warn(ctx, "新音频未被读取，已确认上一条流由本服务推送")
	diagnostic.Start(ctx, "send", "暂停并停止旧流", "QH2P 仅重试一次")
	_ = s.mi.PlayerOp(ctx, s.id, "pause")
	if err := s.mi.PlayerOp(ctx, s.id, "stop"); err != nil {
		return ErrMi
	}
	diagnostic.Start(ctx, "send", "重新推送音频", "")
	if err := s.mi.PlayURL(ctx, s.id, s.model, l.URL); err != nil {
		return ErrMi
	}
	diagnostic.Start(ctx, "output", "等待音箱重新取流", "")
	return nil
}
func (s *Speaker) Push(ctx context.Context, it player.Item, ms int64, replace bool) (player.Delivery, error) {
	// No transport command is allowed until the URL and MP3 have
	// been verified. A temporary voice mute is independent of playback.
	result := player.Delivery{Volume: -1, SourceFailed: true}
	var c *Clip
	reuse := s.active != nil && s.current.Owner == it.Owner && s.current.Song.ID == it.Song.ID && s.active.clip.Healthy()
	if reuse {
		diagnostic.Start(ctx, "music", "复用当前音频", "使用内存缓冲")
		c = s.active.clip
	} else {
		diagnostic.Start(ctx, "music", "获取完整播放权限", music.PlatformLabel(it.Song.ID))
		raw, err := s.resolve(ctx, it)
		if err != nil {
			return result, err
		}
		diagnostic.Start(ctx, "music", "读取音频开头", "验证 MP3 格式")
		c, err = s.open(ctx, raw)
		if err != nil {
			return result, err
		}
	}
	committed := false
	defer func() {
		if !reuse && !committed {
			c.Close()
		}
	}()
	if ms > 0 {
		diagnostic.Start(ctx, "music", "定位音频帧", "")
	}
	start, offset, err := c.Position(ctx, ms)
	if err != nil {
		return result, err
	}
	if ms > 0 {
		diagnostic.Note(ctx, "从 "+(time.Duration(offset)*time.Millisecond).String()+" 开始")
	}
	var tail []byte
	if strings.EqualFold(s.model, "QH2P") {
		tail = silentFrames(c)
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	result.SourceFailed = false
	lease := s.hub.publish(c, start, tail)
	defer func() {
		if !committed {
			lease.Drop()
		}
	}()
	// Xiaomi may acknowledge REPLACE_ALL over native media without ever
	// fetching the new URL. Stop only after a playable source is ready.
	// Same-track seeks take the non-interrupting path with a bounded retry.
	if s.active == nil || ctx.Value(voiceKey{}) != nil {
		diagnostic.Start(ctx, "send", "暂停原播放", "")
		pauseErr := s.mi.PlayerOp(ctx, s.id, "pause")
		if pauseErr != nil {
			diagnostic.Warn(ctx, "暂停未确认，继续尝试停止")
		}
		diagnostic.Start(ctx, "send", "停止原播放", "")
		if pauseErr == nil {
			result.Interrupted = true
		}
		if haltErr := s.mi.PlayerOp(ctx, s.id, "stop"); haltErr != nil {
			if pauseErr != nil {
				return result, ErrMi
			}
			diagnostic.Warn(ctx, "停止未确认，已完成暂停")
		}
		result.Interrupted = true
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	diagnostic.Start(ctx, "send", "推送音频", s.model)
	if err = s.mi.PlayURL(ctx, s.id, s.model, lease.URL); err != nil {
		return result, ErrMi
	}
	result.Interrupted = true
	diagnostic.Start(ctx, "output", "等待音箱取流", "指令已送达，等待实际读取")
	check, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if replace && s.active != nil && strings.EqualFold(s.model, "QH2P") {
		if err = s.retry(check, lease); err != nil {
			return result, err
		}
	}
	select {
	case <-lease.Fetched:
		diagnostic.Note(ctx, "音箱已读取本次音频")
		diagnostic.Start(ctx, "output", "确认播放状态", "")
	case <-check.Done():
		return result, ErrNotFetched
	}
	for {
		p, e := s.mi.PlayStatus(check, s.id)
		if e == nil && p.Playing() && !s.foreign(p) {
			if s.active != nil {
				s.active.Drop()
				if !reuse {
					s.active.clip.Close()
				}
			}
			if p.Position < 0 {
				diagnostic.Note(ctx, "确认在播 · 设备未报告进度，按时间估算")
			} else {
				diagnostic.Note(ctx, "音箱确认在播")
			}
			s.active = lease
			s.panelPlaying = false
			s.panelPaused = false
			s.current = it
			s.offset = offset
			committed = true
			result.Volume = p.Volume
			result.Offset = offset
			result.Duration = it.Song.DurationMS
			if result.Duration <= 0 && p.Duration > 0 && len(tail) == 0 {
				result.Duration = offset + p.Duration
			}
			return result, nil
		}
		select {
		case <-check.Done():
			if e == nil && s.foreign(p) {
				return result, ErrForeign
			}
			if e != nil {
				return result, ErrMi
			}
			return result, ErrNotPlaying
		case <-time.After(300 * time.Millisecond):
		}
	}
}
