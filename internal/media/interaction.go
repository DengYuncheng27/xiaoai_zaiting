package media

import (
	"context"

	"zaiting/internal/diagnostic"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

type voiceKey struct{}

// BeginVoice runs under the destination room's command lock. It may be
// called on behalf of a group, so it never changes the member's own lease.
func (s *Speaker) BeginVoice(ctx context.Context) (context.Context, func()) {
	ctx = context.WithValue(ctx, voiceKey{}, true)
	if mi, ok := s.mi.(interface {
		QuietReply(context.Context, string) func() (bool, error)
	}); ok {
		if release := mi.QuietReply(ctx, s.id); release != nil {
			return ctx, func() {
				changed, err := release()
				if err != nil {
					diagnostic.Start(ctx, "output", "小爱系统声音", "")
					if changed {
						diagnostic.Warn(ctx, "恢复扬声器未确认，正在重试")
					} else {
						diagnostic.Warn(ctx, "临时静音不可用，沿用正常播放控制")
					}
				} else if changed {
					diagnostic.Start(ctx, "output", "小爱系统声音", "已恢复扬声器，保留原音量")
				}
			}
		}
	}
	return ctx, func() {}
}

// A stale Mina status must not override a tap on the speaker. Qualify
// the panel on the current stream first: some firmware keeps the previous
// source's paused state for the entire duration of URL playback.
func (s *Speaker) status(ctx context.Context, final bool) (xiaomi.PlayStatus, error) {
	p, err := s.mi.PlayStatus(ctx, s.id)
	if err != nil || !p.Playing() || s.foreign(p) || s.active == nil {
		return p, err
	}
	if mi, ok := s.mi.(interface {
		PanelPlayback(context.Context, string) int
	}); ok {
		switch mi.PanelPlayback(ctx, s.id) {
		case xiaomi.PlayPlaying:
			s.panelPlaying = true
			s.panelPaused = false
		case xiaomi.PlayPaused:
			s.panelPaused = s.panelPlaying
		case xiaomi.PlayStopped:
			// A padded URL cannot naturally reach EOF at the music
			// boundary. Some controls report stop instead of pause.
			s.panelPaused = s.panelPlaying && len(s.active.tail) > 0
			if s.panelPlaying {
				p.Status = xiaomi.PlayStopped
			}
		default:
			if s.panelPaused || final && s.panelPlaying {
				return p, ErrMi
			}
		}
		if s.panelPaused {
			p.Status = xiaomi.PlayPaused
			// A contradictory "playing" sample can keep counting time
			// after the screen has paused. Freeze on the room clock.
			p.Position = -1
		}
	}
	return p, nil
}

// Automatic transitions require fresh confirmation. An explicit request
// to pause must still reach the device if a status read is unavailable.
func (s *Speaker) PauseAtEnd(ctx context.Context) error {
	p, err := s.status(ctx, true)
	if err != nil {
		return ErrMi
	}
	if s.foreign(p) {
		return ErrForeign
	}
	if !p.Playing() {
		return player.ErrAlreadyPaused
	}
	return s.sendPause(ctx)
}
