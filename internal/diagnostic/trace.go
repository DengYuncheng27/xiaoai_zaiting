// Package diagnostic records a short, bounded timeline of playback events.
// No transcript, credential, device ID, signed URL or audio is stored here.
package diagnostic

import (
	"context"
	"slices"
	"sync"
	"time"
)

const Keep = 12

type Step struct {
	Phase  string `json:"phase"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	At     int64  `json:"at"`
	MS     int64  `json:"ms"`
	State  string `json:"state"`
}
type Run struct {
	ID     uint64 `json:"id"`
	When   int64  `json:"when"`
	Origin string `json:"origin"`
	Action string `json:"action"`
	Title  string `json:"title,omitempty"`
	Artist string `json:"artist,omitempty"`
	State  string `json:"state"`
	Error  string `json:"error,omitempty"`
	MS     int64  `json:"ms"`
	Steps  []Step `json:"steps"`
	owner  string
	start  time.Time
}
type Log struct {
	mu     sync.Mutex
	serial uint64
	runs   []*Run
}
type active struct {
	log *Log
	run *Run
}
type key struct{}

func (l *Log) Begin(ctx context.Context, member, origin, action string) context.Context {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.serial++
	now := time.Now()
	run := &Run{ID: l.serial, When: now.UnixMilli(), Origin: origin, Action: action, State: "pending", owner: member, start: now}
	run.Steps = []Step{{Phase: "input", Label: "收到请求", State: "pending"}}
	l.runs = append([]*Run{run}, l.runs[:min(len(l.runs), Keep-1)]...)
	return context.WithValue(ctx, key{}, active{l, run})
}
func update(ctx context.Context, fn func(*Run)) {
	a, ok := ctx.Value(key{}).(active)
	if !ok {
		return
	}
	a.log.mu.Lock()
	defer a.log.mu.Unlock()
	if a.run.State == "pending" {
		fn(a.run)
	}
}
func Song(ctx context.Context, title, artist string) {
	update(ctx, func(r *Run) { r.Title = title; r.Artist = artist })
}
func (r *Run) closeStep(state string) {
	r.MS = time.Since(r.start).Milliseconds()
	step := &r.Steps[len(r.Steps)-1]
	step.MS = r.MS - step.At
	if step.State == "pending" {
		step.State = state
	}
}
func Start(ctx context.Context, phase, label, detail string) {
	update(ctx, func(r *Run) {
		r.closeStep("ok")
		r.Steps = append(r.Steps, Step{Phase: phase, Label: label, Detail: detail, At: r.MS, State: "pending"})
	})
}
func Note(ctx context.Context, detail string) {
	update(ctx, func(r *Run) { r.Steps[len(r.Steps)-1].Detail = detail })
}
func Warn(ctx context.Context, detail string) {
	update(ctx, func(r *Run) {
		step := &r.Steps[len(r.Steps)-1]
		step.Detail = detail
		step.State = "warn"
	})
}
func End(ctx context.Context, problem string) {
	update(ctx, func(r *Run) {
		r.State = "ok"
		r.Error = problem
		if problem != "" {
			r.State = "error"
		}
		r.closeStep(r.State)
	})
}

// Pass is a deliberate non-takeover, distinct from playing or failing.
func Pass(ctx context.Context) {
	update(ctx, func(r *Run) {
		r.State = "pass"
		r.closeStep("pass")
	})
}
func (l *Log) List(member string, admin bool) []Run {
	l.mu.Lock()
	defer l.mu.Unlock()
	result := make([]Run, 0, len(l.runs))
	for _, it := range l.runs {
		if !admin && it.owner != member {
			continue
		}
		r := *it
		r.Steps = slices.Clone(it.Steps)
		if r.State == "pending" {
			r.closeStep("pending")
		}
		result = append(result, r)
	}
	return result
}
