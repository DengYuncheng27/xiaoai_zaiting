package xiaomi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"zaiting/internal/store"
)

// QuietReply only changes the output mute bit. It never writes an absolute
// volume, pauses playback, or starts a track. The caller joins the worker
// before releasing the room lock, including on cancellation and failed lookups.
func (m *Manager) QuietReply(ctx context.Context, id string) func() (bool, error) {
	p, s := m.panel(id)
	if p == nil || !p.quiet.TryLock() {
		return nil
	}
	release := make(chan struct{})
	done := make(chan struct{})
	var changed bool
	var err error
	go func() {
		defer close(done)
		changed, err = p.hold(ctx, s, release)
		p.quiet.Unlock()
		if errors.Is(err, ErrUnauthorized) || changed && err != nil {
			m.refreshPanels()
		}
	}()
	return sync.OnceValues(func() (bool, error) {
		close(release)
		<-done
		return changed, err
	})
}

func (p *speakerPanel) hold(ctx context.Context, s *Session, release <-chan struct{}) (bool, error) {
	c, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	v, err := p.read(c, s)
	if err != nil || v.muted == nil || *v.muted {
		return false, err
	}
	select {
	case <-release:
		return false, nil
	case <-c.Done():
		return false, c.Err()
	default:
	}

	// Record ownership before changing anything. A crash or a dropped
	// response must not strand the speaker in mute across a restart.
	if err = store.SaveNew(p.journal, time.Now().UTC()); err != nil {
		return false, err
	}
	err = p.setMute(c, s, true)
	var refused *DeviceError
	if errors.As(err, &refused) || errors.Is(err, ErrUnauthorized) {
		_ = os.Remove(p.journal)
		return false, err
	}
	if err == nil {
		select {
		case <-ctx.Done():
		case <-release:
		case <-time.After(7 * time.Second):
		}
	}
	// A lost acknowledgement might still have changed the speaker.
	// Restore with a separate deadline even if this voice turn was cancelled.
	return true, p.restore(s)
}

func (p *speakerPanel) setMute(ctx context.Context, s *Session, on bool) error {
	raw, err := p.client.miotCall(ctx, *s, "/miotspec/prop/set", []map[string]any{
		{"did": p.did, "siid": 2, "piid": 2, "value": on},
	})
	if err != nil {
		return err
	}
	var reply []struct {
		DID  string
		Code *int
	}
	if json.Unmarshal(raw, &reply) != nil || len(reply) != 1 || reply[0].DID != p.did || reply[0].Code == nil {
		return errf(KindProtocol, "speaker mute reply unreadable")
	}
	if code := *reply[0].Code; code != 0 && code != 1 {
		return &DeviceError{Code: code}
	}
	return nil
}

func (p *speakerPanel) restore(s *Session) error {
	var err error
	for range 2 {
		c, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		err = p.setMute(c, s, false)
		if err == nil {
			// An accepted write can still be pending. Confirm the output
			// bit before deleting our recovery record.
			var v panelStatus
			v, err = p.read(c, s)
			if err == nil && (v.muted == nil || *v.muted) {
				err = errf(KindProtocol, "speaker unmute not confirmed")
			}
		}
		cancel()
		if err == nil {
			return os.Remove(p.journal)
		}
	}
	return err
}

func (p *speakerPanel) recoverMute(s *Session) bool {
	if !p.quiet.TryLock() {
		return true
	}
	defer p.quiet.Unlock()
	var at time.Time
	if err := store.Load(p.journal, &at); err != nil {
		return false
	}
	if at.IsZero() {
		return true
	}
	// A much later mute may have been intentional.
	if age := time.Since(at); age < 0 || age > 15*time.Minute {
		return os.Remove(p.journal) == nil
	}
	c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	v, err := p.read(c, s)
	cancel()
	if err != nil || v.muted == nil {
		return false
	}
	if !*v.muted {
		return os.Remove(p.journal) == nil
	}
	return p.restore(s) == nil
}
