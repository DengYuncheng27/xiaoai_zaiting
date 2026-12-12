package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"zaiting/internal/output"
)

func TestPCMBlocks(t *testing.T) {
	for _, size := range []int{4, 65532, 65536, 65536 + 8, 8 * 65536} {
		data := bytes.Repeat([]byte{0xff, 0x0a, 0x0d, 0}, size/4)
		b := &bytes.Buffer{}
		if err := blocks(b, bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		var got []byte
		for {
			var n uint32
			if binary.Read(b, binary.LittleEndian, &n) != nil || n > 65536 {
				t.Fatal("bad block")
			}
			if n == 0 {
				break
			}
			got = append(got, b.Next(int(n))...)
		}
		if b.Len() != 0 || !bytes.Equal(data, got) {
			t.Fatal(size)
		}
	}
	if blocks(io.Discard, strings.NewReader("123")) == nil {
		t.Fatal("partial frame")
	}
}
func TestNativeSilence(t *testing.T) {
	helper := os.Getenv("ZAITING_TEST_RENDERER")
	name := os.Getenv("ZAITING_TEST_OUTPUT")
	if helper == "" || name == "" {
		t.Skip("opt in with an explicit native output")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal("missing decoder")
	}
	p := output.Pair{ID: "out-test", Name: "silence", Level: 0, Kind: "windows", Secret: strings.Repeat("23", 32)}
	h, err := output.New([]output.Pair{p})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	defer server.Close()
	defer h.Close()
	addr := server.Listener.Addr().String()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	r := &renderer{settings: settings{Device: name, FFmpeg: ffmpeg}, helper: helper}
	go func() { done <- output.Receive(ctx, addr, addr, p.ID, p.Secret, r) }()
	for !h.List()[0].Online {
		select {
		case err := <-done:
			t.Fatal(err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	// Silent MPEG-1 Layer III. Also test long-track preparation beyond the
	// original 90-second experiment and an already-running timeline.
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0})
	for i, n := range []int{6500, 240} {
		start := time.Now()
		d, err := h.Prepare(ctx, p.ID, "silence", bytes.Repeat(frame, n))
		if err != nil {
			t.Fatal("prepare", err)
		}
		t.Logf("prepared %s of silence in %s", d, time.Since(start))
		if i == 0 && d < 150*time.Second {
			t.Fatal("short decode", d)
		}
		epoch := time.Now().Add(220 * time.Millisecond)
		if i == 0 {
			epoch = epoch.Add(-100 * time.Second)
		}
		if err = h.Start(ctx, p.ID, "silence", epoch); err != nil {
			t.Fatal("sync", err)
		}
		if err = h.Volume(ctx, p.ID, "silence", 0); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			t.Fatal(err)
		case <-time.After(1800 * time.Millisecond):
		}
		if _, ok := h.Level(p.ID, "silence"); !ok {
			t.Fatal("offline")
		}
		h.Stop(p.ID, "silence")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("child failed to exit")
	}
}
