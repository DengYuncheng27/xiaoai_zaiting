package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"zaiting/internal/auth"
)

// Browser streams live in a separate namespace from anonymous speaker
// leases. A path alone never authorises reading a member's music.
type Browsers struct {
	mu    sync.Mutex
	files map[string]*browserFile
}
type browserFile struct {
	owner, session, tab, provider string
	clip                          *Clip
	last                          time.Time
	timer                         *time.Timer
}

const browserLifetime = 20 * time.Minute
const browserPath = "/api/local/audio/"

func (b *Browsers) forget(key string) {
	f := b.files[key]
	if f == nil {
		return
	}
	f.timer.Stop()
	f.clip.Close()
	delete(b.files, key)
}
func (b *Browsers) expire(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if f := b.files[key]; f != nil {
		if left := browserLifetime - time.Since(f.last); left > 0 {
			f.timer.Reset(left)
			return
		}
		b.forget(key)
	}
}

// Revoke also supports logging out just the current browser, without
// interrupting other family members or touching a speaker.
func (b *Browsers) Revoke(owner, session string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k, f := range b.files {
		if f.owner == owner && (session == "" || session == f.session) {
			b.forget(k)
		}
	}
}

// Revoking one household provider must not interrupt another one's audio.
func (b *Browsers) RevokeProvider(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k, f := range b.files {
		if f.provider == id {
			b.forget(k)
		}
	}
}
func (b *Browsers) RevokeAll() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k := range b.files {
		b.forget(k)
	}
}
func (b *Browsers) Add(owner, session, tab string, c *Clip) string {
	return b.AddFrom(owner, session, tab, "netease", c)
}
func (b *Browsers) AddFrom(owner, session, tab, provider string, c *Clip) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.files == nil {
		b.files = map[string]*browserFile{}
	}
	var oldest string
	for k, f := range b.files {
		if f.owner == owner && f.session == session && f.tab == tab {
			b.forget(k)
			continue
		}
		if oldest == "" || f.last.Before(b.files[oldest].last) {
			oldest = k
		}
	}
	if len(b.files) >= 6 {
		b.forget(oldest)
	}
	path := browserPath + auth.NewToken() + ".mp3"
	f := &browserFile{provider: provider, owner: owner, session: session, tab: tab, clip: c, last: time.Now()}
	f.timer = time.AfterFunc(browserLifetime, func() { b.expire(path) })
	b.files[path] = f
	return path
}
func (b *Browsers) Serve(w http.ResponseWriter, r *http.Request, owner, session string) {
	b.mu.Lock()
	f := b.files[r.URL.Path]
	if f == nil || f.owner != owner || f.session != session || strings.Contains(r.Header.Get("Range"), ",") {
		b.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	f.last = time.Now()
	b.mu.Unlock()
	stream(w, r, f.clip, 0, nil)
}
func stream(w http.ResponseWriter, r *http.Request, c *Clip, offset int64, tail []byte) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Accept-Ranges", "bytes")
	base := reader{ctx, c}
	var content io.ReaderAt = base
	if len(tail) != 0 {
		content = paddedReader{base, tail}
	}
	src := io.NewSectionReader(content, offset, int64(len(c.data)+len(tail))-offset)
	http.ServeContent(w, r, "song.mp3", time.Time{}, src)
}

// Silence gives the offline demo a real browser clock, range requests
// and native seeking without shipping any recordings or producing sound.
func Silence(w http.ResponseWriter, r *http.Request, duration int64) {
	const rate = 8000
	n := int(min(600000, max(1, duration)) * rate / 1000)
	out := make([]byte, 44+n)
	copy(out, "RIFF")
	set := func(at, v int) { binary.LittleEndian.PutUint32(out[at:], uint32(v)) }
	set(4, n+36)
	copy(out[8:], "WAVEfmt ")
	set(16, 16)
	set(20, 1+1<<16)
	set(24, rate)
	set(28, rate)
	set(32, 1+8<<16)
	copy(out[36:], "data")
	set(40, n)
	for i := 44; i < len(out); i++ {
		out[i] = 128
	}
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeContent(w, r, "sample.wav", time.Time{}, bytes.NewReader(out))
}
