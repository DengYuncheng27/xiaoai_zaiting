package media

import (
	"bytes"
	"io"
	"time"
)

// A QH2P can replay a buffered URL without making another HTTP request.
// Keep its decoder away from EOF while the room checks the end and pauses
// the old stream. This never becomes part of the clip or the seek clock.
const speakerTail = 6 * time.Second

func silentFrames(c *Clip) []byte {
	c.mu.Lock()
	b := c.data[:c.ready]
	c.mu.Unlock()
	i := firstFrame(b)
	if i < 0 {
		return nil
	}
	// Match the stream's MPEG version, sample rate and channels. Skip the
	// first frame (possibly a Xing header with a different bitrate).
	first, _ := frame(b[i:])
	h := b[i+first:]
	header := []byte{0xff, h[1] | 1, h[2] & 0xfc, h[3] & 0xc0}
	size, ns := frame(header)
	if size == 0 {
		return nil
	}
	// No CRC, no padding, empty Layer III side information and reservoir.
	silence := make([]byte, size)
	copy(silence, header)
	return bytes.Repeat(silence, int((speakerTail.Nanoseconds()+ns-1)/ns))
}

func withoutTag(b []byte) []byte {
	if n := len(b); n >= 128 && string(b[n-128:n-125]) == "TAG" {
		return b[:n-128]
	}
	return b
}

// Count only complete frames, including the prefix skipped by a seek so
// the result uses the room's absolute timeline. Do not guess from bitrate.
func audioMS(b []byte) int64 {
	b = withoutTag(b)
	i := firstFrame(b)
	if i < 0 {
		return 0
	}
	var elapsed int64
	for i < len(b) {
		size, ns := frame(b[i:])
		if size == 0 || i+size > len(b) {
			return 0
		}
		elapsed += ns
		i += size
	}
	return elapsed / 1e6
}

type paddedReader struct {
	reader
	tail []byte
}

// Present music, silence and the optional ID3v1 footer as one seekable
// response. Keep streaming the original prefix while it is downloading.
func (r paddedReader) ReadAt(dst []byte, off int64) (int, error) {
	if off < 0 || off >= int64(len(r.c.data)+len(r.tail)) {
		return 0, io.EOF
	}
	if int(off)+len(dst) <= len(r.c.data)-128 {
		return r.reader.ReadAt(dst, off)
	}
	b, err := r.c.prefix(r.ctx, len(r.c.data))
	if err != nil {
		return 0, err
	}
	audio := withoutTag(b)
	n := 0
	for _, part := range [][]byte{audio, r.tail, b[len(audio):]} {
		if off >= int64(len(part)) {
			off -= int64(len(part))
			continue
		}
		n += copy(dst[n:], part[off:])
		if n == len(dst) {
			return n, nil
		}
		off = 0
	}
	return n, io.EOF
}
