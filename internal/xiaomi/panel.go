package xiaomi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// QH2P and OH2P expose speaker mute at 2:2 and playing-state at 3:1.
// Microphone mute is a different service. Never infer a property on an
// unknown model, or accept a Mi Home ID from the remote.
type speakerPanel struct {
	client       *Client
	did, journal string
	quiet        sync.Mutex
}

type panelStatus struct {
	state int // -1 when absent
	muted *bool
}

// Called with syncMu. Only the device discovery response links Mina to
// Mi Home. Keep the link in memory and scope crash recovery to this owner.
func (m *Manager) bindPanels(owner string, devices []Device) {
	panels := make(map[string]*speakerPanel)
	for _, d := range devices {
		hw := strings.ToLower(d.Hardware)
		if (hw != "qh2p" && hw != "oh2p") || d.MiotDID == "" || d.DeviceID == "" {
			continue
		}
		if strings.Contains(d.Model, ".") && !strings.EqualFold(d.Model, "xiaomi.wifispeaker."+hw) {
			continue
		}
		key := sha256.Sum256([]byte(owner + "\x00" + d.MiotDID))
		file := filepath.Join(filepath.Dir(m.path), fmt.Sprintf("quiet-%x.json", key[:12]))
		p := m.panels[d.DeviceID]
		if p == nil || p.journal != file {
			p = &speakerPanel{client: m.client, did: d.MiotDID, journal: file}
		}
		panels[d.DeviceID] = p
	}
	m.panels = panels
	if len(panels) > 0 {
		m.refreshPanels()
	}
}

func (m *Manager) refreshPanels() {
	select {
	case m.panelSync <- struct{}{}:
	default:
	}
}

// Never let a token exchange or discovery delay a playback command.
func (m *Manager) panel(id string) (*speakerPanel, *Session) {
	if !m.syncMu.TryLock() {
		return nil, nil
	}
	defer m.syncMu.Unlock()
	p, s := m.panels[id], m.miot
	if p == nil || s == nil {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sess == nil || m.relink || s.UserID != m.sess.UserID {
		return nil, nil
	}
	return p, s
}

// Prime the Mi Home session off the playback path. Only capability counts
// are logged, never speaker names, account IDs, playback or conversation.
func (m *Manager) preparePanels(ctx context.Context) bool {
	m.syncMu.Lock()
	panels := maps.Clone(m.panels)
	m.syncMu.Unlock()
	if len(panels) == 0 {
		return true
	}
	s, err := m.miotSession(ctx, "")
	if err != nil {
		m.log.Warn("小米　暂时无法读取米家音箱状态", "类型", KindOf(err))
		return false
	}
	var playing, mute int
	ok := true
	for id, p := range panels {
		if ctx.Err() != nil {
			return false
		}
		// Discovery or an account change may have completed during
		// the token exchange. Never pair a previous DID with a new login.
		if current, session := m.panel(id); p != current || s != session {
			return false
		}
		c, cancel := context.WithTimeout(ctx, 3*time.Second)
		v, err := p.read(c, s)
		cancel()
		if errors.Is(err, ErrUnauthorized) {
			_, _ = m.miotSession(ctx, s.ServiceToken)
			return false
		}
		if err != nil {
			ok = false
		}
		if v.state >= 0 {
			playing++
		}
		if v.muted != nil {
			mute++
		}
		if current, session := m.panel(id); p != current || s != session || !p.recoverMute(s) {
			ok = false
		}
	}
	m.log.Info("小米　米家音箱检查", "音箱", len(panels), "可读播放状态", playing, "可读扬声器静音", mute)
	return ok
}

func (p *speakerPanel) read(ctx context.Context, s *Session) (panelStatus, error) {
	v := panelStatus{state: -1}
	raw, err := p.client.miotCall(ctx, *s, "/miotspec/prop/get", []map[string]any{
		{"did": p.did, "siid": 3, "piid": 1},
		{"did": p.did, "siid": 2, "piid": 2},
	})
	if err != nil {
		return v, err
	}
	var props []struct {
		DID        string
		SIID, PIID int
		Code       *int
		Value      json.RawMessage
	}
	if json.Unmarshal(raw, &props) != nil {
		return v, errf(KindProtocol, "speaker properties unreadable")
	}
	for _, prop := range props {
		if prop.DID != p.did || prop.Code == nil || *prop.Code != 0 {
			continue
		}
		switch {
		case prop.SIID == 3 && prop.PIID == 1:
			var state *int
			if json.Unmarshal(prop.Value, &state) == nil && state != nil && *state >= PlayStopped && *state <= PlayPaused {
				v.state = *state
			}
		case prop.SIID == 2 && prop.PIID == 2:
			var muted *bool
			if json.Unmarshal(prop.Value, &muted) == nil {
				v.muted = muted
			}
		}
	}
	return v, nil
}

// PanelPlayback is an independent signal, never a reason to claim a
// stream on its own. An unavailable read leaves Mina in control.
func (m *Manager) PanelPlayback(ctx context.Context, id string) int {
	return m.readPanel(ctx, id).state
}

// PanelMuted is a diagnostic hint only. An unavailable reading is unknown.
func (m *Manager) PanelMuted(ctx context.Context, id string) *bool {
	return m.readPanel(ctx, id).muted
}

func (m *Manager) readPanel(ctx context.Context, id string) panelStatus {
	p, s := m.panel(id)
	if p == nil {
		return panelStatus{state: -1}
	}
	c, cancel := context.WithTimeout(ctx, 850*time.Millisecond)
	defer cancel()
	v, err := p.read(c, s)
	if errors.Is(err, ErrUnauthorized) {
		m.refreshPanels()
	}
	return v
}
