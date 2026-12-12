package player

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDiagnosticPrivacyAndLookup(t *testing.T) {
	r, _ := demo(t)
	phrase := "播放邓紫棋的泡沫"
	say(t, r, phrase)
	action, e := Interpret(phrase)
	if e != nil {
		t.Fatal(e)
	}
	if e = r.Voice(t.Context(), "mei", action, 1100); e != nil {
		t.Fatal(e)
	}
	got := r.Diagnostics("mei", false)
	if len(got) != 2 || got[0].Origin != "小爱语音" || got[1].Origin != "文字点歌" || len(r.Diagnostics("second", false)) != 0 || len(r.Diagnostics("second", true)) != 2 {
		t.Fatal(got)
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), phrase) || !strings.Contains(string(b), "歌手别名匹配") || !strings.Contains(string(b), "1.1s") {
		t.Fatal(string(b))
	}
	if e = r.Do(t.Context(), "mei", Action{Kind: "speak", Query: "明天的天气怎么样"}); e == nil {
		t.Fatal("unexpected match")
	}
	run := r.Diagnostics("mei", false)[0]
	if run.State != "error" || run.Title != "" || strings.Contains(run.Error, "天气") {
		t.Fatal(run)
	}
}

func TestLostPlaybackHasItsOwnTrace(t *testing.T) {
	r, now := demo(t)
	d := &dummy{}
	r.device = d
	say(t, r, "播放邓紫棋的泡沫")
	d.err = errors.New("https://sensitive.invalid/audio")
	for range 3 {
		*now = now.Add(3 * time.Second)
		r.Tick(t.Context())
	}
	h := r.Diagnostics("mei", false)
	b, _ := json.Marshal(h)
	if len(h) != 2 || h[0].State != "error" || h[0].Origin != "音箱状态" || r.Status().Problem != h[0].Error || h[1].State != "ok" || strings.Contains(string(b), "sensitive") {
		t.Fatal(string(b))
	}
}
