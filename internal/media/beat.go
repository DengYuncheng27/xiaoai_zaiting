package media

import (
	"bytes"
	"context"
	_ "embed"
	"time"
)

// A short synthesized woodblock with a silent lead-in and tail, 48 kHz MP3
// without a bit reservoir. Repeating it needs no encoder on the server.
//
//go:embed beat.mp3
var beat []byte

// The embedded clip is a sequence of complete MP3 frames without tags.
// Count it once per test so the timer stays aligned with the repeated data.
func beatDuration(b []byte) time.Duration {
	var duration time.Duration
	for len(b) > 0 {
		size, ns := frame(b)
		if size == 0 || size > len(b) {
			return 0
		}
		duration += time.Duration(ns)
		b = b[size:]
	}
	return duration
}

// TestBeat follows exactly the same prepare and clock path as a song, but
// creates no queue entry, playback history, account request or media URL.
func (g *Group) TestBeat(ctx context.Context) (time.Duration, error) {
	n := 20
	if len(g.members) == 1 {
		n = 7
	}
	duration := beatDuration(beat)
	if duration == 0 {
		return 0, ErrDownload
	}
	data := bytes.Repeat(beat, n)
	_, err := g.send(ctx, &Clip{data: data, ready: len(data)}, 0)
	return duration * time.Duration(n), err
}
