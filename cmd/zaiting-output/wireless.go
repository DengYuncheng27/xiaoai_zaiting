package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"time"

	"zaiting/internal/output"
)

// AirPlay and DLNA have their own buffering and clocks. These outputs support
// independent playback only. Do not mistake their heartbeat for a DAC clock.
type wireless struct {
	base  *renderer
	dest  destination
	child renderer
	level int
}

func (r *wireless) Close() { r.child.shutdown(1700 * time.Millisecond) }

func (r *wireless) Execute(ctx context.Context, q output.Command, audio io.Reader) (output.Reply, error) {
	var reply output.Reply
	c := &r.child
	switch q.Op {
	case "probe":
		return reply, nil
	case "stop":
		r.Close()
		return reply, nil
	case "load":
		r.Close()
		cmd := r.base.python(ctx, "play")
		in, err := cmd.StdinPipe()
		if err != nil {
			return reply, err
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			return reply, err
		}
		if err = cmd.Start(); err != nil {
			return reply, err
		}
		c.cmd, c.in, c.out = cmd, in, bufio.NewReader(out)
		timer := time.AfterFunc(14*time.Second, func() { _ = cmd.Process.Kill() })
		defer timer.Stop()
		if json.NewEncoder(in).Encode(map[string]any{"device": r.dest, "length": q.Bytes, "volume": q.Level}) != nil {
			return reply, output.ErrPlayback
		}
		if _, err = io.CopyN(in, audio, int64(q.Bytes)); err != nil {
			return reply, err
		}
		s, err := c.read()
		if err != nil || !s.Ready || s.Frames <= 1024 || s.Frames > output.MaxFrames {
			return reply, output.ErrPlayback
		}
		r.level = q.Level
		reply.Frames = s.Frames
		return reply, nil
	case "ping", "sync":
		if c.cmd == nil {
			return reply, output.ErrPlayback
		}
		if q.Op == "ping" {
			reply.Time = time.Now().UnixMicro()
			return reply, nil
		}
		cmd := c.cmd
		timer := time.AfterFunc(2*time.Second, func() { _ = cmd.Process.Kill() })
		defer timer.Stop()
		var msg struct {
			Volume *int `json:"volume,omitempty"`
		}
		if r.level != q.Level {
			msg.Volume = &q.Level
		}
		if err := json.NewEncoder(c.in).Encode(msg); err != nil {
			return reply, err
		}
		s, err := c.read()
		if err != nil || !s.Armed {
			return reply, output.ErrPlayback
		}
		r.level = q.Level
		return reply, nil
	}
	return reply, output.ErrPlayback
}
