package home

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestLocalBoundaries(t *testing.T) {
	a, err := New(Config{Origin: origin, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct{ path, body string }{
		{"local/audio/unknown.mp3", ""}, {"local/prepare", `{"id":"1","tab":"test123456789"}`}, {"local/interpret", `{"phrase":"随便放点音乐"}`}, {"diagnostics?room=living", ""},
	} {
		if w := request(t, a, p.path, p.body, ""); w.Code != 401 {
			t.Fatal(p.path, w.Code)
		}
	}
}
func TestLocalRequestsDoNotTouchSpeakers(t *testing.T) {
	a, err := New(Config{Origin: origin, Demo: true})
	if err != nil {
		t.Fatal(err)
	}
	before := request(t, a, "state", "", "")
	for _, req := range []struct {
		path, body string
		code       int
		want       string
	}{
		{"local/prepare", `{"id":"01","tab":"test123456789"}`, 400, "无效"},
		{"local/prepare", `{"id":"1","tab":"short"}`, 400, "无效"},
		{"local/prepare", `{"id":"1","tab":"test123456789","url":"other"}`, 400, "无效"},
		{"local/interpret", `{"phrase":"随便放点音乐"}`, 200, `"source":"daily"`},
		{"local/interpret", `{"phrase":"播放邓紫棋的泡沫"}`, 200, "G.E.M.邓紫棋"},
		{"local/interpret", `{"phrase":"下一首播放成都"}`, 200, `"kind":"enqueue"`},
		{"local/interpret", `{"phrase":"今天天气怎么样"}`, 400, "没听出"},
		{"local/prepare", `{"id":"2","tab":"test123456789"}`, 200, "/api/local/demo/2.wav"},
		{"diagnostics?room=local", "", 404, "无效"},
	} {
		w := request(t, a, req.path, req.body, "")
		if w.Code != req.code || !strings.Contains(w.Body.String(), req.want) {
			t.Fatal(req.path, w.Code, w.Body.String())
		}
	}
	w := request(t, a, "local/demo/2.wav", "", "")
	raw := w.Body.Bytes()
	if w.Code != 200 || w.Header().Get("Content-Type") != "audio/wav" || len(raw) != 44+328*8000 || string(raw[:4]) != "RIFF" || !bytes.Equal(raw[44:], bytes.Repeat([]byte{128}, 328*8000)) {
		t.Fatal("invalid silent wav", w.Code, len(raw))
	}
	after := request(t, a, "state", "", "")
	var one, two struct {
		Rooms []struct {
			ID     string
			Player struct {
				Revision uint64
				Playing  bool
			}
		}
	}
	if json.Unmarshal(before.Body.Bytes(), &one) != nil || json.Unmarshal(after.Body.Bytes(), &two) != nil || len(one.Rooms) != 2 || len(two.Rooms) != 2 {
		t.Fatal("missing demo rooms")
	}
	for i, d := range two.Rooms {
		if one.Rooms[i] != d {
			t.Fatal("speaker changed", d.ID)
		}
		if w := request(t, a, "diagnostics?room="+d.ID, "", ""); w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
}
