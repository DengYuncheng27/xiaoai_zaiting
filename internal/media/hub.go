package media

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"zaiting/internal/auth"
)

// A new, unguessable lease for each push is evidence of THIS request's
// arrival, even if the speaker still has the previous track in its buffer.
type Hub struct {
	Origin string
	mu     sync.Mutex
	urls   map[string]*Lease
}
type Lease struct {
	URL      string
	Fetched  chan struct{}
	once     sync.Once
	hub      *Hub
	path     string
	clip     *Clip
	offset   int64
	tail     []byte
	duration func() int64
	timer    *time.Timer
	through  atomic.Int64 // contiguous bytes sent for this URL, excluding the seek prefix
}

func (h *Hub) Publish(c *Clip, offset int64) *Lease {
	return h.publish(c, offset, nil)
}

func (h *Hub) publish(c *Clip, offset int64, tail []byte) *Lease {
	key := "/stream/" + auth.NewToken() + ".mp3"
	l := &Lease{URL: h.Origin + key, path: key, hub: h, clip: c, offset: offset, Fetched: make(chan struct{})}
	if len(tail) > 0 {
		l.tail = tail
		// Only called after the full source was read. A seek creates a new
		// lease with its own transfer evidence.
		l.duration = sync.OnceValue(func() int64 { return audioMS(c.data) })
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.urls == nil {
		h.urls = map[string]*Lease{}
	}
	h.urls[key] = l
	l.timer = time.AfterFunc(2*time.Hour, l.Drop)
	return l
}
func (l *Lease) Drop() {
	l.hub.mu.Lock()
	defer l.hub.mu.Unlock()
	l.timer.Stop()
	delete(l.hub.urls, l.path)
}

func (l *Lease) size() int64 {
	return int64(len(l.clip.data)+len(l.tail)) - l.offset
}

func (l *Lease) fullySent() bool {
	// A player may not read ahead all the way through the silent tail.
	n := int64(len(l.clip.data)) - l.offset
	return n > 0 && l.through.Load() >= n
}

// Count the contiguous prefix once. A tail probe, HEAD or repeated range
// cannot certify a whole transfer. Missing or unordered evidence is safe
// to ignore, as the normal speaker status path is independent of this.
func (l *Lease) sent(w *watched) {
	if w.n <= 0 || w.failed || w.code != 200 && w.code != 206 {
		return
	}
	last := w.start + int64(w.n)
	if last > l.size() || w.code == 206 && last != w.end+1 {
		return
	}
	for {
		have := l.through.Load()
		if have < w.start || have >= last || l.through.CompareAndSwap(have, last) {
			return
		}
	}
}

type watched struct {
	http.ResponseWriter
	code, n    int
	start, end int64
	failed     bool
	l          *Lease
}

func (w *watched) WriteHeader(code int) {
	w.code = code
	if code == 206 {
		var total int64
		n, err := fmt.Sscanf(w.Header().Get("Content-Range"), "bytes %d-%d/%d", &w.start, &w.end, &total)
		if err != nil || n != 3 || total != w.l.size() || w.start < 0 || w.end < w.start || w.end >= total {
			w.failed = true
		}
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *watched) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	w.n += n
	if err != nil || n != len(p) {
		w.failed = true
	}
	// A suffix probe can fetch kilobytes of silence without touching the song.
	if !w.failed && w.n >= 1024 && (w.code == 200 || w.code == 206) && w.start < int64(len(w.l.clip.data))-w.l.offset {
		w.l.once.Do(func() { close(w.l.Fetched) })
	}
	return n, err
}
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if (r.Method != "GET" && r.Method != "HEAD") || strings.Contains(r.Header.Get("Range"), ",") {
		http.NotFound(w, r)
		return
	}
	h.mu.Lock()
	l := h.urls[r.URL.Path]
	h.mu.Unlock()
	if l == nil {
		http.NotFound(w, r)
		return
	}
	out := &watched{ResponseWriter: w, l: l}
	stream(out, r, l.clip, l.offset, l.tail)
	if r.Method == "GET" {
		l.sent(out)
	}
}
