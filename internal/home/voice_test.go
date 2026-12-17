package home

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"zaiting/internal/xiaomi"
)

func TestRecentVoiceShortcut(t *testing.T) {
	a, err := New(Config{Demo: true, Origin: origin})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	v := cursor{initialised: true}
	phrase := "小爱同学，播放邓紫棋的泡沫"
	turns := v.take([]xiaomi.Record{{RequestID: "never-show-this", Time: now.UnixMilli(), Query: phrase}}, now)
	d := a.speakers[0]
	room := a.room(d.ID)
	if len(turns) != 1 {
		t.Fatal(turns)
	}
	if err := a.voiceAction(t.Context(), d, room, "admin", turns[0]); err != nil {
		t.Fatal(err)
	}
	body := request(t, a, "state", "", "").Body.String()
	var res struct{ Rooms []view }
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	last := res.Rooms[0].LatestVoice
	if last == nil || last.Heard != phrase || last.State != "ok" || res.Rooms[1].LatestVoice != nil || strings.Contains(body, "never-show-this") {
		t.Fatal(body)
	}
	history := room.Diagnostics("visitor", false)
	if len(history) != 1 || history[0].ID != last.ID || history[0].Title != "泡沫" || history[0].Heard != phrase {
		t.Fatal(history)
	}
	q, _ := json.Marshal(room.Snapshot())
	if strings.Contains(string(q), phrase) {
		t.Fatal("utterance persisted in queue")
	}
}

func TestVoiceDoesNotReplay(t *testing.T) {
	t0 := time.Unix(20000000, 0)
	rec := func(id, phrase string, t int) xiaomi.Record {
		return xiaomi.Record{RequestID: id, Time: t0.Add(time.Duration(t) * time.Second).UnixMilli(), Query: phrase}
	}
	var v cursor
	take := func(records []xiaomi.Record, now time.Time) bool {
		t.Helper()
		return len(v.take(records, now)) > 0
	}
	prior := rec("past", "播放晴天", -1)
	cmd := rec("fresh", "小爱同学，随便放点音乐", 0)
	if take([]xiaomi.Record{prior}, t0) {
		t.Fatal("replayed old request")
	}
	if a := v.take([]xiaomi.Record{prior, cmd}, t0); len(a) != 1 || a[0].action.Source != "mix" {
		t.Fatal(a)
	}
	if take([]xiaomi.Record{cmd}, t0) {
		t.Fatal("duplicate")
	}
	if take([]xiaomi.Record{rec("fresh", "播放晴天", 1)}, t0.Add(time.Second)) {
		t.Fatal("duplicate upstream request id")
	}
	if take([]xiaomi.Record{rec("other", "打开空调", 2)}, t0.Add(2*time.Second)) {
		t.Fatal("not a music command")
	}
	if take([]xiaomi.Record{rec("stale", "播放晴天", 3)}, t0.Add(time.Minute)) {
		t.Fatal("stale request replayed")
	}
}

func TestVoiceBookingsArriveInTheSamePoll(t *testing.T) {
	now := time.Unix(20000000, 0)
	record := func(id, phrase string, age int) xiaomi.Record {
		return xiaomi.Record{RequestID: id, Time: now.Add(-time.Duration(age) * time.Second).UnixMilli(), Query: phrase}
	}
	var v cursor
	if len(v.take(nil, now)) != 0 {
		t.Fatal("unexpected startup action")
	}
	records := []xiaomi.Record{
		record("third", "下一首放稻香", 2),
		record("old", "播放我喜欢的音乐", 9),
		record("second", "下一首放成都", 4),
		record("first", "随便放点音乐", 6),
		record("second", "下一首放成都", 3),
	}
	turns := v.take(records, now)
	if len(turns) != 3 || turns[0].action.Source != "mix" || turns[1].action.Query != "成都" || turns[2].action.Query != "稻香" || turns[1].stamp >= turns[2].stamp {
		t.Fatal("lost or reordered bookings", turns)
	}
	if len(v.take(records, now)) != 0 {
		t.Fatal("replayed a booking")
	}
	a, err := New(Config{Demo: true, Origin: origin})
	if err != nil {
		t.Fatal(err)
	}
	room := a.room("living")
	for _, turn := range turns {
		if err := room.Voice(t.Context(), "demo", turn.action, now.UnixMilli()-turn.stamp); err != nil {
			t.Fatal(err)
		}
	}
	queue := room.Snapshot().Queue
	if queue.Current.From != "随便听听" || queue.Current.Fresh || len(queue.Next) < 3 || queue.Next[0].Song.Title != "成都" || queue.Next[1].Song.Title != "稻香" || queue.Next[2].From != "随便听听" {
		t.Fatal("bookings did not precede the playlist")
	}
	for _, tt := range []struct {
		phrase string
		count  int
	}{
		{"暂停", 1}, {"打开空调", 0}, {"播放七里香", 2}, {"随便放点音乐", 1},
	} {
		fresh := cursor{initialised: true}
		batch := fresh.take([]xiaomi.Record{record("current", tt.phrase, 0), record("queued", "下一首放晴天", 1), record("stale", "下一首放稻香", 15)}, now)
		if len(batch) != tt.count {
			t.Fatal(tt.phrase, batch)
		}
	}
}

func TestDemoActionAPI(t *testing.T) {
	a, e := New(Config{Demo: true, Origin: origin})
	if e != nil {
		t.Fatal(e)
	}
	for _, req := range []struct {
		path, body string
		code       int
	}{
		{"state", "", 200},
		{"library?source=liked", "", 200},
		{"action", `{"kind":"speak","query":"小爱同学，播放邓紫棋的泡沫","room":"living"}`, 200},
		{"action", `{"kind":"play","room":"study","owner":"someone","query":"2"}`, 400},
		{"action", `{"kind":"play","room":"study","heard":"pretend","query":"2"}`, 400},
		{"action", `{"kind":"play","room":"study","url":"https://example.org"}`, 400},
		{"action", `{"kind":"seek","room":"living","value":131000}`, 200},
		{"music/start", "{}", 403},
		{"mi/start", "{}", 403},
	} {
		w := request(t, a, req.path, req.body, "")
		if w.Code != req.code {
			t.Fatal(req, w.Code, w.Body.String())
		}
	}
	if s := a.room("living").Status(); s.Current.Song.Title != "泡沫" || s.Position < 131000 {
		t.Fatal(s)
	}
	if a.room("study").Status().Playing {
		t.Fatal("wrong speaker affected")
	}
}
