package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"zaiting/internal/output"
	"zaiting/internal/store"
)

// Only Endpoint crosses the TLS channel. Target is an exact, local selector,
// or a JSON description learned through local service discovery.
type destination struct {
	output.Endpoint
	Target string `json:"target"`
}

func endpoint(line string) (destination, bool) {
	fields := strings.Split(line, "\t")
	if len(fields) != 3 || !strings.HasPrefix(fields[0], "@") || len(fields[0]) > 2049 {
		return destination{}, false
	}
	uid, err := hex.DecodeString(fields[0][1:])
	if err != nil || len(uid) == 0 {
		return destination{}, false
	}
	raw, err := hex.DecodeString(fields[1])
	if err != nil || !utf8.Valid(raw) {
		return destination{}, false
	}
	name := []rune(strings.Join(strings.FieldsFunc(string(raw), func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }), " "))
	if len(name) == 0 {
		return destination{}, false
	}
	ep := output.Endpoint{Key: fmt.Sprintf("%x", sha256.Sum256(uid))[:32], Name: string(name[:min(64, len(name))]), Bus: fields[2]}
	return destination{Endpoint: ep, Target: fields[0]}, true
}

// Upgrade a named receiver once. Never follow a change of the system default,
// or reuse the old room for a different output with the same display name.
type anchor struct{ Key string }

func (a *anchor) mark(list []destination, name, path string) {
	if name == "auto" {
		return
	}
	if a.Key == "" {
		var key string
		for _, d := range list {
			if name == d.Target || (name == "built-in" && d.Bus == "builtin") || (name != "built-in" && strings.Contains(strings.ToLower(d.Name), strings.ToLower(name))) {
				if key != "" {
					return
				}
				key = d.Key
			}
		}
		if key == "" {
			return
		}
		a.Key = key
		if path != "" {
			_ = store.Save(path, a)
		}
	}
	for i := range list {
		list[i].Primary = list[i].Key == a.Key
	}
}

type playerLink struct {
	destination
	cancel context.CancelFunc
}
type monitor struct {
	active map[string]playerLink
	start  func(context.Context, destination)
	wg     sync.WaitGroup
}

func (m *monitor) update(ctx context.Context, list []destination) {
	next := make(map[string]destination)
	for _, d := range list {
		if len(next) >= 48 {
			break
		}
		if len(d.Key) == 32 && len(d.Target) > 0 && len(d.Target) <= 8192 {
			next[d.Key] = d
		}
	}
	for key, link := range m.active {
		if d, ok := next[key]; ok && d == link.destination {
			delete(next, key)
			continue
		}
		link.cancel()
		delete(m.active, key)
	}
	for key, d := range next {
		child, cancel := context.WithCancel(ctx)
		m.active[key] = playerLink{d, cancel}
		m.wg.Go(func() { m.start(child, d) })
	}
}
func retry(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(3 * time.Second):
		return true
	}
}
func (r *renderer) connect(ctx context.Context, d destination) {
	var sink output.Renderer
	if d.Bus == "airplay" || d.Bus == "dlna" {
		sink = &wireless{base: r, dest: d}
	} else {
		child := &renderer{settings: r.settings, helper: r.helper, watched: true}
		child.Device = d.Target
		if !d.Primary {
			child.OffsetMS = 0
		}
		sink = child
	}
	for ctx.Err() == nil {
		_ = output.ReceiveEndpoint(ctx, r.Address, r.Host, r.ID, r.Secret, &d.Endpoint, sink)
		if !retry(ctx) {
			return
		}
	}
}
func (r *renderer) python(ctx context.Context, mode string) *exec.Cmd {
	dir := filepath.Dir(r.helper)
	py := "bin/python"
	if runtime.GOOS == "windows" {
		py = "Scripts/python.exe"
	}
	return binaryCommand(ctx, filepath.Join(dir, "py", py), "-B", "-u", filepath.Join(dir, "lan.py"), mode)
}
func (r *renderer) watch(ctx context.Context, network bool, path string) {
	m := monitor{active: map[string]playerLink{}, start: r.connect}
	defer m.wg.Wait()
	var a anchor
	if !network && r.Device != "auto" && store.Load(path, &a) != nil {
		return
	}
	for ctx.Err() == nil {
		cmd := binaryCommand(ctx, r.helper, "--watch")
		if network {
			cmd = r.python(ctx, "watch")
		}
		rd, err := cmd.StdoutPipe()
		if err == nil && cmd.Start() == nil {
			scan := bufio.NewScanner(rd)
			scan.Buffer(nil, 512*1024)
			var list []destination
			for scan.Scan() {
				line := scan.Text()
				if network {
					if json.Unmarshal(scan.Bytes(), &list) != nil {
						break
					}
				} else if line != "." {
					if d, ok := endpoint(line); ok && len(list) < 48 {
						list = append(list, d)
					}
					continue
				} else {
					a.mark(list, r.Device, path)
				}
				m.update(ctx, list)
				list = nil
			}
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		m.update(ctx, nil)
		if !retry(ctx) {
			return
		}
	}
}
func (r *renderer) monitor(ctx context.Context, file string) error {
	var wg sync.WaitGroup
	if r.Network {
		wg.Go(func() { r.watch(ctx, true, "") })
	}
	r.watch(ctx, false, file+".anchor")
	wg.Wait()
	return ctx.Err()
}
