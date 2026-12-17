package media

import (
	"context"
	"strings"

	"zaiting/internal/diagnostic"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

type voiceKey struct{}

// BeginVoice runs under the destination room's command lock. It may be
// called on behalf of a group, so it never changes the member's own lease.
func (s *Speaker) BeginVoice(ctx context.Context) (context.Context, func()) {
	ctx = context.WithValue(ctx, voiceKey{}, true)
	// QH2P can acknowledge unmute but still report mute on later reads.
	// Keep the validated pause/stop handoff without touching system mute.
	if strings.EqualFold(s.model, "QH2P") {
		return ctx, func() {}
	}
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

// The player can report playback and nonzero volume even while muted.
// Never undo a mute we did not set or replay an already fetched track.
func (s *Speaker) checkVoiceOutput(ctx context.Context, volume int) {
	if ctx.Value(voiceKey{}) == nil || !strings.EqualFold(s.model, "QH2P") {
		return
	}
	diagnostic.Start(ctx, "output", "检查扬声器", "未使用临时静音")
	if volume == 0 {
		diagnostic.Warn(ctx, "音箱音量为零，已保留原设置")
		return
	}
	if mi, ok := s.mi.(interface {
		PanelMuted(context.Context, string) *bool
	}); ok {
		if muted := mi.PanelMuted(ctx, s.id); muted != nil {
			if *muted {
				diagnostic.Warn(ctx, "音箱报告静音，无法确认出声。请检查扬声器静音设置")
			} else {
				diagnostic.Note(ctx, "音箱报告未静音，本次未修改静音设置")
			}
			return
		}
	}
	diagnostic.Note(ctx, "未使用临时静音，暂时读不到扬声器状态")
}

// A stale Mina status must not override a tap on the speaker. Qualify
// the panel on the current stream first: some firmware keeps the previous
// source's paused state for the entire duration of URL playback.
func (s *Speaker) status(ctx context.Context, final bool) (xiaomi.PlayStatus, error) {
	return s.readStatus(ctx, final, false)
}

func (s *Speaker) readStatus(ctx context.Context, final, confirmingPause bool) (xiaomi.PlayStatus, error) {
	mi, hasPanel := s.mi.(interface {
		PanelPlayback(context.Context, string) int
	})
	// Only race a qualified panel against Mina on an explicit pause.
	// A foreign ID always wins, even if the panel responds first.
	var panel chan int
	if confirmingPause && hasPanel && s.panelPlaying && s.active != nil {
		c, cancel := context.WithCancel(ctx)
		defer cancel()
		panel = make(chan int, 1)
		go func() { panel <- mi.PanelPlayback(c, s.id) }()
	}
	p, err := s.mi.PlayStatus(ctx, s.id)
	if err != nil || !p.Playing() || s.foreign(p) || s.active == nil {
		return p, err
	}
	if hasPanel {
		var state int
		if panel != nil {
			select {
			case state = <-panel:
			case <-ctx.Done():
				return p, ctx.Err()
			}
		} else {
			state = mi.PanelPlayback(ctx, s.id)
		}
		switch state {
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
	// Automatic handoff must never escalate to a stop.
	if err := s.mi.PlayerOp(ctx, s.id, "pause"); err != nil {
		return ErrMi
	}
	return nil
}
