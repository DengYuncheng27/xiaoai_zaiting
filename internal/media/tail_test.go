package media

import (
	"bytes"
	"context"
	"fmt"
	"net/http/httptest"
	"strconv"
	"testing"
	"testing/synctest"
	"time"
	"zaiting/internal/music"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

func TestSpeakerTailFrames(t *testing.T) {
	for _, header := range [][]byte{
		{0xff, 0xfa, 0xe2, 0x58}, // MPEG-1, joint stereo, CRC and padding
		{0xff, 0xf3, 0x82, 0xc0}, // MPEG-2, mono
		{0xff, 0xe3, 0x84, 0x00}, // MPEG-2.5, stereo
	} {
		n, ns := frame(header)
		b := make([]byte, n)
		copy(b, header)
		other := bytes.Clone(header)
		other[2] -= 0x10 // VBR
		size, _ := frame(other)
		musicBytes := bytes.Repeat(append(b, append(other, make([]byte, size-4)...)...), 50)
		c := &Clip{data: musicBytes, ready: len(musicBytes)}
		tail := silentFrames(c)
		if got := audioMS(musicBytes); got != 100*ns/1e6 {
			t.Fatalf("VBR duration %d", got)
		}
		if got := audioMS(tail); got < speakerTail.Milliseconds() || got > speakerTail.Milliseconds()+ns/1e6+1 {
			t.Fatalf("silent tail duration %d", got)
		}
		for len(tail) > 0 {
			n, d := frame(tail)
			if n < 4 || n > len(tail) || d != ns || tail[3]>>6 != header[3]>>6 || tail[1]&1 == 0 || !bytes.Equal(tail[4:n], make([]byte, n-4)) {
				t.Fatal("bad silence frame")
			}
			tail = tail[n:]
		}
		if audioMS(musicBytes[:len(musicBytes)-1]) != 0 {
			t.Fatal("trusted a truncated frame")
		}
	}
}

func TestSpeakerTailRanges(t *testing.T) {
	h := &Hub{}
	c := clip(200)
	tag := append([]byte("TAG"), make([]byte, 125)...)
	audio := append([]byte("ID3\x04\x00\x00\x00\x00\x00\x05abcde"), c.data...)
	c.data = append(bytes.Clone(audio), tag...)
	c.ready = len(c.data)
	source := bytes.Clone(c.data)
	tail := silentFrames(c)
	for _, offset := range []int64{0, 15 + 417*67} {
		l := h.publish(c, offset, tail)
		defer l.Drop()
		want := bytes.Join([][]byte{audio[offset:], tail, tag}, nil)
		request := func(method, span string) []byte {
			t.Helper()
			w := httptest.NewRecorder()
			req := httptest.NewRequest(method, l.URL, nil)
			if span != "" {
				req.Header.Set("Range", span)
			}
			h.ServeHTTP(w, req)
			if span == "" && (w.Code != 200 || w.Header().Get("Content-Length") != strconv.Itoa(len(want))) || span != "" && w.Code != 206 {
				t.Fatal(w.Code, w.Header())
			}
			return w.Body.Bytes()
		}
		boundary := len(audio) - int(offset)
		if len(request("HEAD", "")) != 0 || !bytes.Equal(request("GET", "bytes=-4096"), want[len(want)-4096:]) ||
			!bytes.Equal(request("GET", fmt.Sprintf("bytes=%d-%d", boundary-10, boundary+9)), want[boundary-10:boundary+10]) || l.fullySent() {
			t.Fatal("probe or boundary read marked completion")
		}
		select {
		case <-l.Fetched:
			t.Fatal("silence alone acknowledged playback")
		default:
		}
		first := request("GET", "bytes=0-4095")
		if l.fullySent() {
			t.Fatal("partial audio marked complete")
		}
		last := request("GET", "bytes=4096-")
		if !bytes.Equal(append(first, last...), want) || !l.fullySent() || l.duration() != 5224 {
			t.Fatal("bad range handoff", l.duration())
		}
		if !bytes.Equal(request("GET", ""), want) || !bytes.Equal(c.data, source) {
			t.Fatal("original clip changed")
		}
	}
}

// Exercise the actual room, URL handler and speaker on a virtual clock.
// The fake consumes the whole MP3 immediately, then stays in "playing".
type cachedSpeaker struct {
	testMi
	hub     *Hub
	streams [][]byte
}

func (m *cachedSpeaker) PlayStatus(context.Context, string) (xiaomi.PlayStatus, error) {
	return xiaomi.PlayStatus{Status: xiaomi.PlayPlaying, Position: -1}, nil
}
func (m *cachedSpeaker) PlayURL(_ context.Context, _, _, url string) error {
	w := httptest.NewRecorder()
	m.hub.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
	m.streams = append(m.streams, w.Body.Bytes())
	return nil
}

func TestQH2PDoesNotReachReplay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &Hub{}
		mi := &cachedSpeaker{hub: h}
		s := New(mi, h, func(context.Context, player.Item) (string, error) { return "", nil }, "one", "QH2P")
		s.open = func(context.Context, string) (*Clip, error) { return clip(1000), nil }
		defer s.Release()
		r, err := player.Open(music.Demo{}, s, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = r.Do(t.Context(), "one", player.Action{Kind: "start", Source: "liked"}); err != nil {
			t.Fatal(err)
		}
		first := r.Status().Current.Song.ID
		start := time.Now()
		if len(mi.streams) != 1 || !bytes.HasPrefix(mi.streams[0], fakeAudio(1000)) {
			t.Fatal("original audio changed")
		}
		end := audioMS(fakeAudio(1000))
		eof := audioMS(mi.streams[0])
		for len(mi.streams) == 1 && time.Since(start).Milliseconds() < eof {
			time.Sleep(600 * time.Millisecond)
			r.Tick(t.Context())
		}
		at := time.Since(start).Milliseconds()
		if at < end || at >= eof || at > end+2200 || len(mi.streams) != 2 || !r.Status().Playing || r.Status().Current.Song.ID == first {
			t.Fatal("missed the handoff", end, at, eof, r.Status())
		}
	})
}
