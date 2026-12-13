package xiaomi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"zaiting/internal/store"
)

type panelCloud struct {
	mu                                        sync.Mutex
	muted, refused, missing, unknown, loseAck bool
	restoreFailures                           int
	state                                     int
	sets                                      []bool
	applied                                   chan struct{}
}

func (f *panelCloud) writes() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sets)
}

func panelManager(t *testing.T, f *panelCloud) (*Manager, *speakerPanel) {
	t.Helper()
	f.applied = make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		var body struct {
			Datasource int
			Params     []struct {
				DID        string
				SIID, PIID int
				Value      *bool
			}
		}
		if r.Method != "POST" || r.FormValue("signature") == "" || json.Unmarshal([]byte(r.FormValue("data")), &body) != nil {
			t.Error("unsigned or malformed panel request")
			w.WriteHeader(400)
			return
		}
		for _, p := range body.Params {
			if p.DID != "test" || (p.SIID != 2 || p.PIID != 2) && (p.SIID != 3 || p.PIID != 1) {
				t.Error("unrelated device or property", p)
				w.WriteHeader(400)
				return
			}
		}
		switch r.URL.Path {
		case "/miotspec/prop/get":
			if body.Datasource != 2 || len(body.Params) != 2 {
				t.Error("not a live read", body)
			}
			if f.missing {
				fmt.Fprint(w, `{"code":0,"result":[{"did":"test","siid":2,"piid":2,"code":-1,"value":false},{"did":"test","siid":3,"piid":1,"code":0,"value":null}]}`)
				return
			}
			if f.unknown {
				fmt.Fprint(w, `{"code":0,"result":[{"did":"another","siid":2,"piid":2,"code":0,"value":false},{"did":"another","siid":3,"piid":1,"code":0,"value":2}]}`)
				return
			}
			fmt.Fprintf(w, `{"code":0,"result":[{"did":"test","siid":2,"piid":2,"code":0,"value":%t},{"did":"test","siid":3,"piid":1,"code":0,"value":%d}]}`, f.muted, f.state)
		case "/miotspec/prop/set":
			if len(body.Params) != 1 || body.Params[0].SIID != 2 || body.Params[0].PIID != 2 || body.Params[0].Value == nil {
				t.Error("only speaker mute may be changed")
				w.WriteHeader(400)
				return
			}
			on := *body.Params[0].Value
			f.sets = append(f.sets, on)
			if f.refused || (!on && f.restoreFailures > 0) {
				f.restoreFailures--
				fmt.Fprint(w, `{"code":0,"result":[{"did":"test","code":-700}]}`)
				return
			}
			f.muted = on
			if on {
				f.applied <- struct{}{}
				if f.loseAck {
					w.WriteHeader(502)
					return
				}
			}
			fmt.Fprint(w, `{"code":0,"result":[{"did":"test","code":0}]}`)
		default:
			t.Error("unexpected playback operation", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	t.Cleanup(srv.Close)
	m, err := NewManager(NewClient(Endpoints{Miot: srv.URL}), filepath.Join(t.TempDir(), "xiaomi.json"), nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	m.sess = &Session{UserID: "owner", PassToken: "pass"}
	m.miot = &Session{UserID: "owner", PassToken: "pass", ServiceToken: "service", SSecurity: "AAECAwQFBgcICQoLDA0ODw==", ObtainedAt: time.Now()}
	m.bindPanels(m.sess.UserID, []Device{
		{Hardware: "QH2P", DeviceID: "one", MiotDID: "test", Model: "xiaomi.wifispeaker.qh2p"},
		{Hardware: "oh2p", DeviceID: "two", MiotDID: "other"},
		{Hardware: "OH2P", DeviceID: "wrong", MiotDID: "other", Model: "another.wifispeaker.oh2p"},
		{Hardware: "UNKNOWN", DeviceID: "unknown", MiotDID: "other"},
		{Hardware: "QH2P", DeviceID: "missing"},
	})
	return m, m.panels["one"]
}

func TestPanelScopeAndFreshStatus(t *testing.T) {
	cloud := &panelCloud{state: PlayPaused}
	m, p := panelManager(t, cloud)
	if p == nil || m.panels["two"] == nil || len(m.panels) != 2 || m.PanelPlayback(t.Context(), "one") != PlayPaused {
		t.Fatal("model filtering or status")
	}
	for _, id := range []string{"unknown", "missing", "wrong", "test", "unbound"} {
		if m.PanelPlayback(t.Context(), id) != -1 || m.QuietReply(t.Context(), id) != nil {
			t.Fatal("accepted unrelated device", id)
		}
	}
	m.syncMu.Lock()
	if m.PanelPlayback(t.Context(), "one") != -1 {
		t.Error("panel read during sync")
	}
	m.syncMu.Unlock()
	m.sess.UserID = "new"
	if m.QuietReply(t.Context(), "one") != nil {
		t.Fatal("old account")
	}
	m.bindPanels("new", []Device{{DeviceID: "one", Hardware: "QH2P", MiotDID: "test"}})
	if m.panels["one"].journal == p.journal {
		t.Fatal("account recovery names collided")
	}
	if err := m.Unlink(); err != nil || m.PanelPlayback(t.Context(), "one") != -1 {
		t.Fatal(err)
	}
}

func TestQuietOwnsOnlyTemporarySpeakerMute(t *testing.T) {
	for _, scenario := range []string{"success", "canceled", "already muted", "unknown", "other device", "denied", "missing journal", "lost acknowledgement", "retry", "restart"} {
		t.Run(scenario, func(t *testing.T) {
			f := &panelCloud{state: PlayPlaying}
			switch scenario {
			case "already muted":
				f.muted = true
			case "unknown":
				f.missing = true
			case "other device":
				f.unknown = true
			case "denied":
				f.refused = true
			case "lost acknowledgement":
				f.loseAck = true
			case "retry":
				f.restoreFailures = 1
			case "restart":
				f.restoreFailures = 2
			}
			m, p := panelManager(t, f)
			if scenario == "missing journal" {
				p.journal = t.TempDir()
			}
			if (f.missing || f.unknown) && m.PanelPlayback(t.Context(), "one") != -1 {
				t.Fatal("invalid property treated as playback")
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			release := m.QuietReply(ctx, "one")
			if release == nil {
				t.Fatal("no guard")
			}
			expect := []bool{true, false}
			switch scenario {
			case "already muted", "unknown", "other device", "missing journal", "denied":
				// Wait for the read to finish without asking the worker
				// to leave early; the ineligible cases must exit by themselves.
				p.quiet.Lock()
				p.quiet.Unlock()
				changed, err := release()
				if scenario == "denied" {
					if changed || err == nil || !slices.Equal(f.writes(), []bool{true}) {
						t.Fatal(changed, err, f.writes())
					}
				} else if changed || len(f.writes()) != 0 {
					t.Fatal("touched unowned mute", changed, err, f.writes())
				}
				return
			default:
				select {
				case <-f.applied:
				case <-time.After(3 * time.Second):
					t.Fatal("never muted")
				}
			}
			if !f.loseAck {
				if _, err := os.Stat(p.journal); err != nil {
					t.Fatal("mute without journal", err)
				}
				if another := m.QuietReply(ctx, "one"); another != nil {
					t.Fatal("overlapping mute")
				}
			}
			if scenario == "canceled" {
				cancel()
			}
			changed, err := release()
			if !changed || (err != nil) != (scenario == "restart") {
				t.Fatal(changed, err)
			}
			release() // idempotent
			switch scenario {
			case "retry":
				expect = append(expect, false)
			case "restart":
				if !p.recoverMute(m.miot) {
					t.Fatal("failed to repair interrupted restore")
				}
				expect = append(expect, false, false)
			}
			if !slices.Equal(f.writes(), expect) {
				t.Fatal("wrong control sequence", f.writes())
			}
			if _, err := os.Stat(p.journal); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("stale ownership", err)
			}
		})
	}
}

func TestRecoveryOnlyRestoresARecentOwnedMute(t *testing.T) {
	for _, tc := range []struct {
		age     time.Duration
		muted   bool
		restore bool
	}{
		{time.Minute, true, true}, {time.Minute, false, false}, {time.Hour, true, false},
	} {
		f := &panelCloud{muted: tc.muted}
		m, p := panelManager(t, f)
		delete(m.panels, "two")
		if err := store.SaveNew(p.journal, time.Now().Add(-tc.age)); err != nil {
			t.Fatal(err)
		}
		if !m.preparePanels(t.Context()) || !m.preparePanels(t.Context()) {
			t.Fatal("recovery")
		}
		if got := f.writes(); tc.restore && !slices.Equal(got, []bool{false}) || !tc.restore && len(got) > 0 {
			t.Fatal(tc, got)
		}
	}
}
