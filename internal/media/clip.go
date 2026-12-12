// Package media passes authorised MP3 streams to a speaker without sharing
// account cookies or writing a music cache to the Mac.
package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"zaiting/internal/online"
)

const maxSize = 32 << 20
const prime = 48 << 10

var ErrDownload = errors.New("未能从音乐平台读取音频，请稍后再试")
var ErrFormat = errors.New("这首歌没有可用的 MP3 音频")
var ErrSeek = errors.New("这首歌暂时无法跳到这个位置")

// Clip's single producer fills a fixed buffer, announcing new bytes after
// each read. Concurrent HTTP range readers only see the committed prefix.
type Clip struct {
	data   []byte
	mu     sync.Mutex
	ready  int
	more   chan struct{}
	err    error
	cancel context.CancelFunc
}

func (c *Clip) Close() {
	if c.cancel != nil {
		c.cancel()
	}
}
func (c *Clip) Healthy() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.err == nil }
func (c *Clip) grow(n int, err error) {
	c.mu.Lock()
	c.ready += n
	c.err = err
	close(c.more)
	c.more = make(chan struct{})
	c.mu.Unlock()
}
func (c *Clip) prefix(ctx context.Context, n int) ([]byte, error) {
	for {
		c.mu.Lock()
		ready, err, ch := c.ready, c.err, c.more
		c.mu.Unlock()
		if ready >= n {
			return c.data[:ready], nil
		}
		if err != nil {
			return nil, err
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

type reader struct {
	ctx context.Context
	c   *Clip
}

func (r reader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= int64(len(r.c.data)) {
		return 0, io.EOF
	}
	end := min(len(r.c.data), int(off)+len(p))
	b, err := r.c.prefix(r.ctx, end)
	if err != nil {
		return 0, err
	}
	n := copy(p, b[off:end])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func allowed(u *url.URL) bool {
	return u.Scheme == "https" && u.User == nil && u.Port() == "" && online.AudioOrigin(u.Hostname()) != ""
}

// Open does not send a music platform session cookie to the CDN. It buffers just
// enough for playback to start, then reads ahead while the speaker listens.
func Open(ctx context.Context, raw string) (*Clip, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, ErrDownload
	}
	if u.Scheme == "http" {
		u.Scheme = "https"
	}
	if !allowed(u) {
		return nil, ErrDownload
	}
	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 3 || !allowed(req.URL) || online.AudioOrigin(req.URL.Hostname()) != online.AudioOrigin(u.Hostname()) {
			return ErrDownload
		}
		req.Header.Set("Referer", online.AudioOrigin(u.Hostname()))
		return nil
	}}
	return download(ctx, client, u.String())
}

func download(ctx context.Context, client *http.Client, raw string) (*Clip, error) {
	lifetime, cancel := context.WithTimeout(context.Background(), 65*time.Second)
	// The HTTP request that initiated playback ends before the song download.
	// Only cancellation while preparing should abort the independent reader.
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	req, err := http.NewRequestWithContext(lifetime, http.MethodGet, raw, nil)
	if err != nil {
		cancel()
		return nil, ErrDownload
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", online.AudioOrigin(req.URL.Hostname()))
	req.Header.Set("Accept-Encoding", "identity")
	rsp, err := client.Do(req)
	if err != nil {
		cancel()
		return nil, ErrDownload
	}
	fail := func(e error) (*Clip, error) { cancel(); rsp.Body.Close(); return nil, e }
	if rsp.StatusCode != 200 {
		return fail(ErrDownload)
	}
	if rsp.ContentLength > maxSize {
		return fail(errors.New("单曲超过 32 MB，超出内存播放上限"))
	}
	if rsp.ContentLength == 0 || strings.HasPrefix(rsp.Header.Get("Content-Type"), "text/") {
		return fail(online.ErrNoAudio)
	}
	c := &Clip{more: make(chan struct{}), cancel: cancel}
	if rsp.ContentLength < 0 {
		b, e := io.ReadAll(io.LimitReader(rsp.Body, maxSize+1))
		if e != nil || len(b) > maxSize {
			return fail(ErrDownload)
		}
		c.data = b
		c.ready = len(b)
	} else {
		c.data = make([]byte, rsp.ContentLength)
		need := min(len(c.data), prime)
		if _, err := io.ReadFull(rsp.Body, c.data[:need]); err != nil {
			return fail(ErrDownload)
		}
		c.ready = need
		// Some files have large ID3 album pictures in front of the audio.
		if skip := tagEnd(c.data[:need]); skip >= need-4096 {
			target := min(len(c.data), skip+prime)
			if _, err := io.ReadFull(rsp.Body, c.data[need:target]); err != nil {
				return fail(ErrDownload)
			}
			c.ready = target
		}
	}
	if firstFrame(c.data[:c.ready]) < 0 {
		return fail(ErrFormat)
	}
	if !stop() {
		return fail(ErrDownload)
	}
	go func() {
		defer rsp.Body.Close()
		defer cancel()
		for at := c.ready; at < len(c.data); {
			got, err := io.ReadFull(rsp.Body, c.data[at:min(at+64*1024, len(c.data))])
			if err != nil {
				c.grow(got, ErrDownload)
				return
			}
			c.grow(got, nil)
			at += got
		}
	}()
	return c, nil
}

func tagEnd(b []byte) int {
	if len(b) < 10 || !bytes.Equal(b[:3], []byte("ID3")) {
		return 0
	}
	size := 0
	for _, n := range b[6:10] {
		if n >= 128 {
			return 0
		}
		size = size*128 + int(n)
	}
	return size + 10
}

// frame returns the byte count and sample duration of one MPEG Layer III frame.
func frame(b []byte) (int, int64) {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe0 != 0xe0 || b[1]>>1&3 != 1 {
		return 0, 0
	}
	ver, br, sr := b[1]>>3&3, b[2]>>4, b[2]>>2&3
	if ver == 1 || br == 0 || br == 15 || sr == 3 {
		return 0, 0
	}
	rate := [...]int{44100, 48000, 32000}[sr]
	pad := int(b[2] >> 1 & 1)
	if ver == 3 {
		kb := [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[br]
		return 144000*kb/rate + pad, 1152 * 1e9 / int64(rate)
	}
	if ver == 0 {
		rate /= 4
	} else {
		rate /= 2
	}
	kb := [...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[br]
	return 72000*kb/rate + pad, 576 * 1e9 / int64(rate)
}
func firstFrame(b []byte) int {
	for i := tagEnd(b); i+4 <= len(b); i++ {
		n, _ := frame(b[i:])
		if n == 0 || i+n+4 > len(b) {
			continue
		}
		if next, _ := frame(b[i+n:]); next > 0 {
			return i
		}
	}
	return -1
}

// Position uses real frame durations, even for variable-bitrate tracks.
func (c *Clip) Position(ctx context.Context, ms int64) (int64, int64, error) {
	if ms == 0 {
		return 0, 0, nil
	}
	if ms < 0 || ms > 24*60*60*1000 {
		return 0, 0, ErrSeek
	}
	b, err := c.prefix(ctx, 0)
	if err != nil {
		return 0, 0, err
	}
	i := firstFrame(b)
	if i < 0 {
		return 0, 0, ErrSeek
	}
	var elapsed int64
	for i+4 <= len(c.data) {
		if i+4 > len(b) {
			b, err = c.prefix(ctx, min(len(c.data), i+prime))
			if err != nil {
				return 0, 0, err
			}
		}
		n, duration := frame(b[i:])
		if n == 0 {
			return 0, 0, ErrSeek
		}
		if elapsed+duration > ms*1e6 {
			return int64(i), elapsed / 1e6, nil
		}
		elapsed += duration
		i += n
	}
	return 0, 0, ErrSeek
}
