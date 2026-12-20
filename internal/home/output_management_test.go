package home

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zaiting/internal/media"
	"zaiting/internal/output"
	"zaiting/internal/player"
)

type beatSink struct{ active atomic.Bool }

func (b *beatSink) Close() { b.active.Store(false) }
func (b *beatSink) Execute(_ context.Context, q output.Command, r io.Reader) (output.Reply, error) {
	switch q.Op {
	case "load":
		n, err := io.Copy(io.Discard, r)
		if err != nil || n < 30000 {
			return output.Reply{}, output.ErrPlayback
		}
		return output.Reply{Frames: 600000}, nil
	case "sync":
		b.active.Store(true)
	case "ping":
		return output.Reply{Time: time.Now().UnixMicro()}, nil
	case "stop":
		b.Close()
	}
	return output.Reply{}, nil
}

func TestPrivateReceiverKit(t *testing.T) {
	dir := t.TempDir()
	h, err := output.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(Config{Dir: dir, Origin: origin, MiPlay: &media.MiPlay{Outputs: h}})
	if err != nil {
		t.Fatal(err)
	}
	token, err := a.members.signin(keys{Name: "Owner", Password: "test-password", Setup: a.members.code}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	admin := cookieName + "=" + token
	const body = `{"name":"书房电脑","kind":"windows","bundle":true}`
	if request(t, a, "outputs/pair", body, admin).Code != 409 || h.HasPairs() {
		t.Fatal("missing files used a pairing slot")
	}
	base := filepath.Join(dir, "receivers", "windows-amd64")
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"output.exe", "zaiting-output.exe", "receiver.json", "personal.txt"} {
		if os.WriteFile(filepath.Join(base, name), []byte("mock-"+name), 0600) != nil {
			t.Fatal("fixture")
		}
	}
	if !slices.Equal(a.receiverPackages(), []string{"windows"}) {
		t.Fatal("packages")
	}
	w := request(t, a, "outputs/pair", body, admin)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("unsafe package response")
	}
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(z.File) != 4 {
		t.Fatal("wrong package")
	}
	var cfg struct {
		Secret, ID string
		Discover   bool
	}
	for _, file := range z.File {
		if file.Mode()&0077 != 0 || file.Name == "personal.txt" {
			t.Fatal("private file included")
		}
		if file.Name == "receiver.json" {
			rd, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			if err = json.NewDecoder(rd).Decode(&cfg); err != nil {
				t.Fatal(err)
			}
			rd.Close()
		}
	}
	if !h.Has(cfg.ID) || !cfg.Discover || len(cfg.Secret) != 64 {
		t.Fatal("invalid configuration")
	}
}
func TestDeviceLifecycleAndBeat(t *testing.T) {
	dir := t.TempDir()
	h, err := output.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(Config{Dir: dir, Origin: origin, MiPlay: &media.MiPlay{Outputs: h}})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Attach(func(id, model string) player.Device { t.Fatal("wrong transport"); return nil }, http.NotFoundHandler()); err != nil {
		t.Fatal(err)
	}
	token, err := a.members.signin(keys{Name: "Owner", Password: "test-password", Setup: a.members.code}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	cookie := cookieName + "=" + token
	check := func(path string, v any, want int) []byte {
		t.Helper()
		body := ""
		if v != nil {
			data, _ := json.Marshal(v)
			body = string(data)
		}
		resp := request(t, a, path, body, cookie)
		if resp.Code != want {
			t.Fatalf("%s got %d want %d", path, resp.Code, want)
		}
		return resp.Body.Bytes()
	}
	if a.canGroup() || request(t, a, "outputs", "", "").Code != 401 {
		t.Fatal("unpaired app")
	}
	check("guest-access", object{"enabled": true}, 200)
	if request(t, a, "outputs/pair", `{"name":"PC","kind":"mac"}`, "").Code != 403 {
		t.Fatal("pairing key leaked")
	}
	var config struct {
		Host, ID, Secret, Device string
		Discover                 bool
	}
	if json.Unmarshal(check("outputs/pair", object{"name": "电脑", "kind": "mac"}, 200), &config) != nil || config.Device != "auto" || !config.Discover || len(config.Secret) != 64 {
		t.Fatal("bad pairing config")
	}
	srv := httptest.NewServer(a.Handler(http.NotFoundHandler()))
	defer srv.Close()
	defer h.Close()
	addr := srv.Listener.Addr().String()
	ids := map[string]string{}
	sinks := map[string]*beatSink{}
	for i, bus := range []string{"builtin", "usb", "bluetooth", "airplay", "dlna"} {
		ep := output.Endpoint{Key: fmt.Sprintf("%032x", i+1), Bus: bus, Name: bus}
		if bus == "usb" || bus == "bluetooth" {
			ep.Name = "同名音箱"
		}
		if bus == "airplay" {
			ep.Mirror = "0123456789abcdef"
		}
		b := &beatSink{}
		sinks[bus] = b
		go func() { _ = output.ReceiveEndpoint(t.Context(), addr, config.Host, config.ID, config.Secret, &ep, b) }()
		for limit := time.Now().Add(3 * time.Second); len(h.Inventory()) < i+1; {
			if time.Now().After(limit) {
				t.Fatal("endpoint unavailable")
			}
			time.Sleep(time.Millisecond)
		}
		id := h.Inventory()[i].ID
		ids[bus] = id
		if a.room(id) != nil {
			t.Fatal("visible before pin")
		}
		check("outputs", object{"id": id, "add": true}, 200)
		if a.room(id) == nil {
			t.Fatal("new room unavailable")
		}
	}
	for _, path := range []string{"state", "outputs"} {
		if strings.Contains(string(check(path, nil, 200)), config.Secret) {
			t.Fatal("pairing secret in response")
		}
	}
	devices, err := a.available(t.Context())
	if err != nil || !slices.Equal(devices, []string{ids["builtin"], ids["usb"], ids["bluetooth"]}) {
		t.Fatal("group eligibility", err, devices)
	}
	air, local, usb := ids["airplay"], ids["builtin"], ids["usb"]
	check("group", groupEdit{Source: local, Members: []string{local, air}}, 409)
	check("outputs", object{"id": air, "offset": 20}, 409)
	check("calibration", beatRequest{Output: local, Reference: air}, 409)
	check("calibration", beatRequest{Output: air, Reference: usb}, 409)
	start := func(q beatRequest) string {
		var ack struct {
			ID       string
			Duration int
		}
		if json.Unmarshal(check("calibration", q, 200), &ack) != nil || ack.ID == "" || ack.Duration < 4000 || ack.Duration > 15000 {
			t.Fatal("test clock", ack.Duration)
		}
		return ack.ID
	}
	bt := start(beatRequest{Output: ids["bluetooth"]})
	if !sinks["bluetooth"].active.Load() || sinks["usb"].active.Load() || sinks["builtin"].active.Load() {
		t.Fatal("Bluetooth audition must use only the selected endpoint")
	}
	check("devices", deviceEdit{Action: "remove", IDs: []string{usb, ids["bluetooth"]}}, 409)
	check("calibration", beatRequest{Stop: bt}, 200)
	check("devices", deviceEdit{Action: "remove", IDs: []string{air}}, 200)
	if a.room(air) != nil || strings.Contains(string(check("outputs", nil, 200)), `"id":"`+air+`"`) {
		t.Fatal("removed device still visible")
	}
	check("outputs", object{"id": air, "add": true}, 409)
	check("devices", deviceEdit{Action: "restore", IDs: []string{air}}, 200)
	sid := start(beatRequest{Output: usb, Reference: local})
	if !sinks["builtin"].active.Load() || !sinks["usb"].active.Load() {
		t.Fatal("missing beat")
	}
	check("calibration", beatRequest{Stop: "old"}, 200)
	check("outputs", object{"id": usb, "hidden": true}, 409)
	check("outputs", object{"id": usb, "offset": -15}, 200)
	check("calibration", beatRequest{Stop: sid}, 200)
	if sinks["builtin"].active.Load() || sinks["usb"].active.Load() {
		t.Fatal("test leaked")
	}
	id := start(beatRequest{Output: air})
	if a.conflict("0123456789abcdef", nil) != errMirror {
		t.Fatal("mirror takeover")
	}
	check("calibration", beatRequest{Stop: id}, 200)
	check("outputs", object{"id": usb, "hidden": true}, 200)
	if a.room(usb) != nil {
		t.Fatal("hidden room available")
	}
	check("outputs", object{"id": usb, "add": true, "alias": "音响"}, 200)
	if a.room(usb) == nil || a.room(usb).Status().Revision != 0 || a.room(usb).Status().Playing {
		t.Fatal("beat changed queue")
	}
}
