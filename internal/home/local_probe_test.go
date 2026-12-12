//go:build neteaseprobe

package home

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/store"
)

// Optional server-side read-only integration probe. There is deliberately
// no Xiaomi client and no audio output. Report only success/failure.
func probeAccount(t *testing.T) (*online.Netease, profile) {
	t.Helper()
	root := os.Getenv("ZAITING_PROBE_DIR")
	if root == "" {
		t.Skip("set ZAITING_PROBE_DIR to the read-only data volume")
	}
	var members struct{ People []profile }
	if store.Load(filepath.Join(root, "members.json"), &members) != nil {
		t.Fatal("unable to read member profiles")
	}
	var owner profile
	for _, p := range members.People {
		if p.Admin {
			owner = p
			break
		}
	}
	if owner.ID == "" {
		t.Fatal("missing admin")
	}
	n := &online.Netease{Client: &http.Client{Timeout: 10 * time.Second}, File: filepath.Join(root, "cloud-"+owner.ID+".json")}
	if n.Load() != nil || !n.Linked() {
		t.Fatal("music service not linked")
	}
	n.File = ""
	return n, owner
}

func TestNeteaseBrowserRanges(t *testing.T) {
	n, owner := probeAccount(t)
	a := &App{preparing: make(chan struct{}, 1)}
	a.members.music = n
	a.services = music.NewServices("", music.Household{Cloud: n})
	a.lib = a.services
	defer a.browsers.Revoke(owner.ID, "")
	call := func(path, body string) object {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/local/"+path, strings.NewReader(body))
		v, status, err := a.localAPI(httptest.NewRecorder(), req, owner, "local-check")
		if err != nil || status != 200 {
			t.Fatalf("%s unsuccessful, status %d", path, status)
		}
		return v.(object)
	}
	result := call("interpret", `{"phrase":"播放邓紫棋的泡沫"}`)
	song := result["action"].(object)["song"].(music.Song)
	payload, _ := json.Marshal(object{"id": song.ID, "tab": "read-only-check"})
	out := call("prepare", string(payload))
	path := out["path"].(string)
	if !strings.HasPrefix(path, "/api/local/audio/") {
		t.Fatal("unexpected resource")
	}
	read := func(method, rng, session string, want int) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		w := httptest.NewRecorder()
		_, status, err := a.localAPI(w, req, owner, session)
		if err != nil || status != 0 || w.Code != want {
			t.Fatalf("media response %d, want %d", w.Code, want)
		}
		return w
	}
	read("GET", "bytes=0-1023", "other-check", 404)
	head := read("HEAD", "", "local-check", 200)
	var size int
	if _, err := fmt.Sscan(head.Header().Get("Content-Length"), &size); err != nil || size < 8192 || head.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatal("invalid MP3 response")
	}
	for _, at := range []int{0, size / 2, size - 4096} {
		w := read("GET", fmt.Sprintf("bytes=%d-%d", at, at+4095), "local-check", 206)
		if w.Body.Len() != 4096 {
			t.Fatal("incomplete audio range")
		}
	}
	t.Log("member lookup, full track, session isolation, HEAD and three audio ranges verified")
}
