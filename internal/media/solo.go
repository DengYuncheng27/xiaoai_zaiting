package media

import (
	"context"
	"errors"
	"slices"
	"time"

	"zaiting/internal/diagnostic"
	"zaiting/internal/music"
	"zaiting/internal/player"
)

// Solo selects the transport before playback. Polls, volume and pause stay
// on the confirmed route even if discovery changes underneath the session.
type Solo struct {
	*Group
	native      player.Device
	usingNative bool
	retryAt     time.Time
	binding     func(player.Item) int64
	login       int64
	item        player.Item
	held        bool
	position    int64
}

func (b *MiPlay) Solo(id string, resolve Resolve, binding func(player.Item) int64, native player.Device) *Solo {
	local := &MiPlay{base: b.base + "solo/", token: b.token, http: b.http}
	return &Solo{Group: local.Group([]string{id}, resolve), native: native, binding: binding}
}

func (s *Solo) LocalClock() bool { return !s.usingNative }

// Older senders have only one shared solo slot. Only the per-room sender
// implements ready. This reads a local snapshot, never starts discovery.
func (s *Solo) ready(ctx context.Context) bool {
	c, cancel := context.WithTimeout(ctx, 350*time.Millisecond)
	defer cancel()
	state, err := s.bridge.call(c, castRequest{cmd: "ready"})
	return err == nil && slices.Contains(state.Devices, s.members[0])
}

func (s *Solo) BeginVoice(ctx context.Context) (context.Context, func()) {
	// The voice source may belong to a group whose lock is independent of
	// this room. Do not read mutable playback state from this callback.
	if d, ok := s.native.(interface {
		BeginVoice(context.Context) (context.Context, func())
	}); ok && !s.ready(ctx) {
		return d.BeginVoice(ctx)
	}
	return ctx, func() {}
}

func (s *Solo) Report(ctx context.Context) (player.Feedback, error) {
	if s.usingNative {
		return s.native.Report(ctx)
	}
	return s.Group.Report(ctx)
}

func (s *Solo) PauseAtEnd(ctx context.Context) error {
	if d, ok := s.native.(interface{ PauseAtEnd(context.Context) error }); ok && s.usingNative {
		return d.PauseAtEnd(ctx)
	}
	return s.Pause(ctx)
}

func (s *Solo) transport(ctx context.Context, command string) (castState, error) {
	c, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	state, err := s.control(c, castRequest{cmd: command, stream: s.stream})
	if err == nil && (state.Paused != (command == "pause") || state.Frames[s.members[0]] == 0 || state.Elapsed < 0) {
		err = ErrConnect
	}
	return state, err
}

func (s *Solo) Pause(ctx context.Context) error {
	if s.usingNative {
		return s.native.Pause(ctx)
	}
	diagnostic.Start(ctx, "output", "局域网暂停", "保留妙播连接")
	_, err := s.transport(ctx, "pause")
	if errors.Is(err, ErrSession) {
		s.Release()
		return nil
	}
	return err
}

func (s *Solo) SuspendAt(ms int64) {
	if s.usingNative {
		if d, ok := s.native.(interface{ SuspendAt(int64) }); ok {
			d.SuspendAt(ms)
		} else {
			s.Release()
		}
		return
	}
	s.position = ms
	s.held = s.stream != ""
}

func (s *Solo) Release() {
	s.held = false
	if s.usingNative {
		s.native.Release()
		s.usingNative = false
	}
	s.item = player.Item{}
	s.login = 0
	s.Group.Release()
}

func (s *Solo) Volume(ctx context.Context, v int) error {
	if s.stream != "" {
		err := s.Group.Volume(ctx, v)
		if !errors.Is(err, ErrSession) || !s.held {
			return err
		}
		s.Release()
	}
	return s.native.Volume(ctx, v)
}

func (s *Solo) preferNative(ctx context.Context, it player.Item) bool {
	if s.stream != "" || s.native == nil {
		return false
	}
	if s.usingNative && sameRecording(s.item, it) || time.Now().Before(s.retryAt) {
		return true
	}
	if s.ready(ctx) {
		return false
	}
	if ctx.Err() == nil {
		s.retryAt = time.Now().Add(15 * time.Second)
		diagnostic.Note(ctx, "未发现可用的单台妙播，沿用小米播放")
	}
	return true
}

func (s *Solo) nativeResult(it player.Item, d player.Delivery, err error) (player.Delivery, error) {
	if err == nil {
		s.usingNative, s.item = true, it
	} else if d.Interrupted && !s.usingNative {
		s.native.Release()
	}
	return d, err
}

func (s *Solo) Push(ctx context.Context, it player.Item, ms int64, replace bool) (player.Delivery, error) {
	login := s.binding(it)
	if s.held && s.position == ms && sameRecording(s.item, it) && login != 0 && login == s.login {
		diagnostic.Start(ctx, "output", "局域网继续播放", "沿用已暂停的妙播连接")
		state, err := s.transport(ctx, "resume")
		if err == nil {
			s.held = false
			return player.Delivery{Offset: s.offset + state.Elapsed, Volume: s.update(state)}, nil
		}
		// Never start a second stream when the first result is ambiguous.
		if !errors.Is(err, ErrSession) && !errors.Is(err, ErrConnect) {
			return player.Delivery{Interrupted: true}, err
		}
		s.Release()
		diagnostic.Warn(ctx, "妙播连接已失效，从保存的进度重新连接")
	}
	// A resume/seek on a native stream must preserve the native clip.
	// Retry discovery on a different song after a brief cooldown.
	if s.preferNative(ctx, it) {
		if ctx.Err() != nil {
			return player.Delivery{}, ctx.Err()
		}
		d, err := s.native.Push(ctx, it, ms, replace)
		return s.nativeResult(it, d, err)
	}
	diagnostic.Start(ctx, "music", "准备局域网音频", music.PlatformLabel(it.Song.ID))
	failed := player.Delivery{Volume: -1, SourceFailed: true}
	raw, err := s.resolve(ctx, it)
	if err != nil {
		return failed, err
	}
	open := Open
	speaker, nativeSpeaker := s.native.(*Speaker)
	if nativeSpeaker {
		open = speaker.open
	}
	clip, err := open(ctx, raw)
	if err != nil {
		return failed, err
	}
	// The sender needs the complete MP3 before decoding. Keep a slow CDN
	// outside the sender's control loop so other rooms can still pause.
	if _, err = clip.prefix(ctx, len(clip.data)); err != nil {
		clip.Close()
		return failed, err
	}
	d, err := s.send(ctx, clip, ms)
	// Only an explicit rejection before takeover permits a second route.
	// Never send a cloud command on a timeout or a group conflict.
	if nativeSpeaker && (s.stream == "" || s.held) && errors.Is(err, errNoReceiver) && ctx.Err() == nil {
		if s.held {
			// A rejected replacement may leave the paused cast alive. Group.Pause
			// stops only its exact key and also accepts an already expired key.
			diagnostic.Warn(ctx, "妙播未接收新歌，检查暂停的会话")
			diagnostic.Start(ctx, "send", "结束旧的妙播会话", "确认暂停的连接已释放")
			stopCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			stopErr := s.Group.Pause(stopCtx)
			cancel()
			if stopErr != nil {
				clip.Close()
				return d, stopErr
			}
			s.Release()
		}
		s.retryAt = time.Now().Add(time.Minute)
		diagnostic.Warn(ctx, "妙播未能建立连接，复用本次音频改用小米播放")
		d, err = speaker.pushClip(ctx, it, ms, replace, clip, login, false, false)
		return s.nativeResult(it, d, err)
	}
	clip.Close()
	if err == nil {
		if s.usingNative {
			s.native.Release()
		}
		s.usingNative = false
		s.item, s.login, s.held = it, login, false
	}
	return d, err
}
