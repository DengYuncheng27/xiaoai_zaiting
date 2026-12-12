// zaiting-output is a login-session audio renderer. Device selection and
// binary paths are local, private settings. The server only sends MP3 data,
// a playback instant in the sound card's clock, and software gain.
package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"zaiting/internal/output"
	"zaiting/internal/store"
)

type settings struct {
	ID       string `json:"id"`
	Secret   string `json:"secret"`
	Host     string `json:"host"`
	Address  string `json:"address"`
	Device   string `json:"device"`
	FFmpeg   string `json:"ffmpeg"`
	OffsetMS int    `json:"offsetMs"`
	Discover bool   `json:"discover"`
	Network  bool   `json:"network"`
}
type renderer struct {
	settings
	helper    string
	watched   bool
	lastProbe time.Time
	cmd       *exec.Cmd
	in        io.WriteCloser
	out       *bufio.Reader
}
type status struct {
	Boot, Ready, Armed  bool
	Frames, Time, Error int64
	Jumps, XRuns        int
}

func (r *renderer) read() (status, error) {
	var s status
	b, err := r.out.ReadSlice('\n')
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	return s, err
}
func (r *renderer) Close() {
	r.shutdown(800 * time.Millisecond)
}
func (r *renderer) shutdown(grace time.Duration) {
	if r.cmd == nil {
		return
	}
	_ = r.in.Close()
	child := r.cmd.Process
	reap := time.AfterFunc(grace, func() { _ = child.Kill() })
	_ = r.cmd.Wait()
	reap.Stop()
	r.cmd = nil
}
func binaryCommand(ctx context.Context, exe string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, exe, args...)
	quiet(c)
	return c
}
func (r *renderer) probe(ctx context.Context) error {
	if r.watched || !r.lastProbe.IsZero() && time.Since(r.lastProbe) < 12*time.Second {
		return nil
	}
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	args := []string{r.Device, "--probe"}
	if r.Device == "auto" {
		args = []string{"--list"}
	}
	if err := binaryCommand(c, r.helper, args...).Run(); err != nil {
		return err
	}
	r.lastProbe = time.Now()
	return nil
}
func (r *renderer) prepare(ctx context.Context, q output.Command, mp3 io.Reader) (output.Reply, error) {
	r.Close()
	var reply output.Reply
	c := binaryCommand(ctx, r.helper, r.Device)
	in, err := c.StdinPipe()
	if err != nil {
		return reply, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return reply, err
	}
	if err = c.Start(); err != nil {
		return reply, err
	}
	r.cmd, r.in, r.out = c, in, bufio.NewReader(out)
	deadline := time.AfterFunc(15*time.Second, func() { _ = c.Process.Kill() })
	defer deadline.Stop()
	if s, err := r.read(); err != nil || !s.Boot {
		return reply, output.ErrPlayback
	}
	if _, err = fmt.Fprintf(in, "prepare %.2f\n", float64(q.Level)/100); err != nil {
		return reply, err
	}
	// Decode exactly the segment supplied to the AAC sender. Restrict FFmpeg
	// to a pipe and a single audio demuxer. Neither process writes an audio file.
	decodeCtx, cancel := context.WithTimeout(ctx, 14*time.Second)
	defer cancel()
	decoder := binaryCommand(decodeCtx, r.FFmpeg, "-nostdin", "-v", "error", "-protocol_whitelist", "pipe", "-f", "mp3", "-i", "pipe:0",
		"-map", "0:a:0", "-vn", "-ac", "2", "-ar", "48000", "-f", "s16le", "pipe:1")
	decoder.Stdin = mp3
	pcm, err := decoder.StdoutPipe()
	if err != nil {
		return reply, err
	}
	if err = decoder.Start(); err != nil {
		return reply, err
	}
	err = blocks(in, pcm)
	if err != nil {
		cancel()
	}
	if e := decoder.Wait(); e != nil || err != nil {
		return reply, output.ErrPlayback
	}
	s, err := r.read()
	if err != nil || !s.Ready || s.Frames <= 1024 {
		return reply, output.ErrPlayback
	}
	reply.Frames = s.Frames
	return reply, nil
}

// Framed PCM keeps the control pipe usable after decoding. Never permit
// an unbounded stream or a partial stereo sample to reach the renderer.
func blocks(w io.Writer, pcm io.Reader) error {
	b := make([]byte, 4+65536)
	total := 1024
	for {
		n, err := io.ReadFull(pcm, b[4:])
		total += n / 4
		if n%4 != 0 || total > output.MaxFrames {
			return output.ErrPlayback
		}
		if n > 0 {
			binary.LittleEndian.PutUint32(b, uint32(n))
			if _, e := w.Write(b[:4+n]); e != nil {
				return e
			}
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			_, e := w.Write([]byte{0, 0, 0, 0})
			return e
		}
		if err != nil {
			return err
		}
	}
}
func (r *renderer) Execute(ctx context.Context, q output.Command, audio io.Reader) (output.Reply, error) {
	var v output.Reply
	switch q.Op {
	case "probe":
		return v, r.probe(ctx)
	case "load":
		return r.prepare(ctx, q, audio)
	case "stop":
		r.Close()
		r.lastProbe = time.Time{}
		return v, nil
	case "sync", "ping":
		if r.cmd == nil {
			return v, output.ErrPlayback
		}
		line := "ping\n"
		if q.Op == "sync" {
			line = fmt.Sprintf("sync %d %.2f\n", q.Epoch+int64(r.OffsetMS)*1000, float64(q.Level)/100)
		}
		child := r.cmd.Process
		deadline := time.AfterFunc(2*time.Second, func() { _ = child.Kill() })
		defer deadline.Stop()
		if _, err := io.WriteString(r.in, line); err != nil {
			return v, err
		}
		s, err := r.read()
		if err != nil || q.Op == "sync" && !s.Armed || q.Op == "ping" && s.Time <= 0 {
			return v, output.ErrPlayback
		}
		return output.Reply{Time: s.Time, Error: s.Error, Jumps: s.Jumps, XRuns: s.XRuns}, nil
	}
	return v, output.ErrPlayback
}

func run() error {
	file := flag.String("config", "", "private receiver config")
	check := flag.Bool("check", false, "verify local binaries and selected output without playback")
	flag.Parse()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	if *file == "" {
		*file = filepath.Join(dir, "receiver.json")
	}
	var r renderer
	if store.Load(*file, &r.settings) != nil || r.ID == "" || len(r.Secret) != 64 || r.Host == "" || r.Device == "" || r.OffsetMS < -1000 || r.OffsetMS > 1000 {
		return output.ErrPair
	}
	if r.Address == "" {
		r.Address = r.Host
	}
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	r.helper = filepath.Join(dir, "output"+suffix)
	if r.FFmpeg == "" {
		r.FFmpeg = filepath.Join(dir, "ffmpeg"+suffix)
		if _, e := os.Stat(r.FFmpeg); os.IsNotExist(e) {
			if ffmpeg, e := exec.LookPath("ffmpeg"); e == nil && filepath.IsAbs(ffmpeg) {
				r.FFmpeg = ffmpeg
			} else if runtime.GOOS == "darwin" {
				r.FFmpeg = "/opt/homebrew/bin/ffmpeg"
			}
		}
	}
	if !filepath.IsAbs(r.FFmpeg) {
		return output.ErrPair
	}
	if _, err = os.Stat(r.FFmpeg); err != nil {
		return output.ErrPlayback
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *check {
		if r.probe(ctx) != nil || binaryCommand(ctx, r.FFmpeg, "-version").Run() != nil {
			return output.ErrOffline
		}
		fmt.Println("output ready")
		return nil
	}
	if r.Discover || r.Device == "auto" {
		return r.monitor(ctx, *file)
	}
	for ctx.Err() == nil {
		err = output.Receive(ctx, r.Address, r.Host, r.ID, r.Secret, &r)
		r.lastProbe = time.Time{}
		if errors.Is(err, output.ErrPlayback) {
			fmt.Fprintln(os.Stderr, "audio device unavailable")
		}
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
	return nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Cannot start paired output. Check local configuration and device.")
		os.Exit(1)
	}
}
