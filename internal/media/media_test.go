package media

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
	"zaiting/internal/diagnostic"
	"zaiting/internal/music"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

func fakeAudio(frames int) []byte {
	// MPEG-1 Layer III, 128 kbps, 44.1 kHz, padded with zeros.
	b := make([]byte, 417)
	copy(b, []byte{0xff, 0xfb, 0x90, 0})
	return bytes.Repeat(b, frames)
}
func clip(n int) *Clip {
	data := fakeAudio(n)
	return &Clip{data: data, ready: len(data), more: make(chan struct{})}
}
func TestFrames(t *testing.T) {
	c := clip(200)
	c.data = append([]byte("ID3\x04\x00\x00\x00\x00\x00\x05abcde"), c.data...)
	c.ready = len(c.data)
	a, pos, err := c.Position(t.Context(), 2010)
	if err != nil || pos < 1980 || pos > 2010 || (a-15)%417 != 0 {
		t.Fatal(a, pos, err)
	}
	if _, _, err = c.Position(t.Context(), 30000); err != ErrSeek {
		t.Fatal("out of range")
	}
	if firstFrame([]byte("<html>")) != -1 {
		t.Fatal("expected non-mp3")
	}
}
func TestAuthorizationBoundary(t *testing.T) {
	for _, path := range []string{"http://m8.music.126.net/file", "https://localhost", "https://music.163.com.evil.test", "https://abc@music.163.com/path", "https://m4.music.126.net:8443"} {
		u, _ := url.Parse(path)
		if allowed(u) {
			t.Fatal(path)
		}
	}
	u, _ := url.Parse("https://m8.music.126.net/test.mp3")
	if !allowed(u) {
		t.Fatal("blocked cdn")
	}
}
func TestProgressiveDownloadAndRanges(t *testing.T) {
	origin := fakeAudio(1000)
	stream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("credentials leaked")
		}
		w.Header().Set("Content-Length", "417000")
		w.Write(origin[:65536])
		w.(http.Flusher).Flush()
		w.Write(origin[65536:])
	}))
	defer stream.Close()
	ctx, cancel := context.WithCancel(t.Context())
	c, err := download(ctx, stream.Client(), stream.URL)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	hub := &Hub{}
	l := hub.Publish(c, 417)
	for _, req := range []struct {
		method, rng string
		size, code  int
	}{{"HEAD", "", 0, 200}, {"GET", "bytes=-128", 128, 206}, {"GET", "bytes=5000000-", 0, 416}, {"GET", "bytes=0-8191", 8192, 206}, {"GET", "", 416583, 200}} {
		r := httptest.NewRequest(req.method, l.URL, nil)
		if req.rng != "" {
			r.Header.Set("Range", req.rng)
		}
		w := httptest.NewRecorder()
		hub.ServeHTTP(w, r)
		if w.Code != req.code || (w.Code < 400 && w.Body.Len() != req.size) {
			t.Fatal(req, w.Code, w.Body.Len())
		}
		if req.size < 1024 {
			select {
			case <-l.Fetched:
				t.Fatal("probe marked playback")
			default:
			}
		}
	}
	select {
	case <-l.Fetched:
	default:
		t.Fatal("not marked")
	}
	l.Drop()
	w := httptest.NewRecorder()
	hub.ServeHTTP(w, httptest.NewRequest("GET", l.URL, nil))
	if w.Code != 404 {
		t.Fatal("stale lease")
	}
}

type testMi struct {
	calls   []string
	id      string
	status  int
	fetchOn int
	count   int
}

func (m *testMi) PlayURL(ctx context.Context, id, model, u string) error {
	m.calls = append(m.calls, "push")
	m.count++
	if m.count == m.fetchOn {
		rsp, err := http.Get(u)
		if err != nil {
			return err
		}
		defer rsp.Body.Close()
		_, err = io.Copy(io.Discard, rsp.Body)
		return err
	}
	return nil
}
func (m *testMi) PlayStatus(context.Context, string) (xiaomi.PlayStatus, error) {
	return xiaomi.PlayStatus{Status: m.status, AudioID: m.id, Position: 500}, nil
}
func (m *testMi) PlayerOp(_ context.Context, _, action string) error {
	m.calls = append(m.calls, action)
	return nil
}
func (m *testMi) SetVolume(context.Context, string, int) error { return nil }

type progressMi struct {
	testMi
	statusReport xiaomi.PlayStatus
}

func (m *progressMi) PlayStatus(context.Context, string) (xiaomi.PlayStatus, error) {
	return m.statusReport, nil
}

func TestSeekOffsetNeverBecomesAClockSample(t *testing.T) {
	for _, model := range []string{"QH2P", "OH2P"} {
		m := &progressMi{}
		s := New(m, &Hub{}, nil, "test", model)
		s.offset = 60000
		for _, step := range []struct {
			status    int
			raw, want int64
		}{
			{xiaomi.PlayPlaying, -1, -1},
			{xiaomi.PlayPlaying, 0, -1},
			{xiaomi.PlayPlaying, 0, -1},
			{xiaomi.PlayPlaying, 6200, 66200},
			{xiaomi.PlayPlaying, 0, -1},
			{xiaomi.PlayPaused, 0, 60000},
			{xiaomi.PlayPaused, 8000, 68000},
		} {
			m.statusReport = xiaomi.PlayStatus{Status: step.status, Position: step.raw}
			report, err := s.Report(t.Context())
			if err != nil || report.Position != step.want {
				t.Fatalf("%s status %d, stream position %d: got %d, want %d (%v)", model, step.status, step.raw, report.Position, step.want, err)
			}
		}
	}
}

func TestSpeakerAcknowledgeIsNotPlayback(t *testing.T) {
	h := &Hub{}
	srv := httptest.NewServer(h)
	defer srv.Close()
	h.Origin = srv.URL
	for _, c := range []struct {
		name, model, id string
		fetch, status   int
		err             error
		calls           string
	}{
		{"new-retry", "QH2P", xiaomi.OurAudioID, 2, 1, nil, "push,pause,stop,push"},
		{"new-without-id", "QH2P", "", 2, 1, nil, "push,pause,stop,push"},
		{"old-first", "OH2P", xiaomi.OurAudioID, 1, 1, nil, "push"},
		{"old-no-fetch", "OH2P", xiaomi.OurAudioID, 0, 1, ErrNotFetched, "push"},
		{"status-paused", "QH2P", xiaomi.OurAudioID, 1, 2, ErrNotPlaying, "push"},
		{"foreign", "QH2P", "other", 0, 1, ErrForeign, "push"},
	} {
		t.Run(c.name, func(t *testing.T) {
			mi := &testMi{status: c.status, id: c.id, fetchOn: c.fetch}
			s := New(mi, h, nil, "123", c.model)
			it := player.Item{Song: music.Sample(2), Owner: "person"}
			s.current = it
			s.active = h.Publish(clip(1000), 0)
			s.active.once.Do(func() { close(s.active.Fetched) })
			defer s.Release()
			s.retryDelay = time.Millisecond
			s.timeout = 120 * time.Millisecond
			var log diagnostic.Log
			op := log.Begin(t.Context(), "person", "网页", "跳转")
			d, err := s.Push(op, it, 1000, true)
			diagnostic.End(op, player.Message(err))
			run := log.List("person", false)[0]
			last := run.Steps[len(run.Steps)-1]
			if err == nil && (last.Label != "确认播放状态" || last.State != "ok") || err != nil && last.State != "error" {
				t.Fatal(run)
			}
			retried := false
			for _, step := range run.Steps {
				if step.State == "warn" && step.Label == "等待音箱取流" {
					retried = true
				}
			}
			if retried != (c.fetch == 2) {
				t.Fatal(run)
			}
			if err != c.err || strings.Join(mi.calls, ",") != c.calls {
				t.Fatal(err, mi.calls)
			}
			if err == nil {
				got, _ := s.Report(t.Context())
				if got.Position != d.Offset+500 {
					t.Fatal(got)
				}
			}
		})
	}
}
func TestConcurrentReaders(t *testing.T) {
	c := &Clip{data: make([]byte, 4096), more: make(chan struct{})}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			b := make([]byte, 4096)
			if n, e := (reader{t.Context(), c}).ReadAt(b, 0); e != nil || n != 4096 {
				t.Error(e)
			}
		})
	}
	c.grow(2048, nil)
	c.grow(2048, nil)
	wg.Wait()
}
