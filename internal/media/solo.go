package media

import (
	"context"
	"errors"
	"time"

	"zaiting/internal/diagnostic"
	"zaiting/internal/player"
)

// Solo uses a separate sender session so a different room can continue
// multi-room playback. Only idle volume changes use the native device.
type Solo struct {
	*Group
	native   player.Device
	binding  func(player.Item) int64
	login    int64
	item     player.Item
	held     bool
	position int64
}

func (b *MiPlay) Solo(id string, resolve Resolve, binding func(player.Item) int64, native player.Device) *Solo {
	local := &MiPlay{base: b.base + "solo/", token: b.token, http: b.http}
	return &Solo{Group: local.Group([]string{id}, resolve), native: native, binding: binding}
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
	diagnostic.Start(ctx, "output", "局域网暂停", "保留妙播连接")
	_, err := s.transport(ctx, "pause")
	if errors.Is(err, ErrSession) {
		s.Release()
		return nil
	}
	return err
}

func (s *Solo) SuspendAt(ms int64) {
	s.position = ms
	s.held = s.stream != ""
}

func (s *Solo) Release() {
	s.held = false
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
	// Start discovery while the platform prepares audio. No playback
	// command is sent until the MP3 is available.
	if s.stream == "" {
		scan, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		go func() { _, _ = s.bridge.Devices(scan) }()
	}
	d, err := s.Group.Push(ctx, it, ms, replace)
	if err == nil {
		s.item, s.login, s.held = it, login, false
	}
	return d, err
}
