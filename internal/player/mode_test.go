package player

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"zaiting/internal/music"
)

func TestSingleRepeatVersusManualRequests(t *testing.T) {
	r, now := demo(t)
	say(t, r, "小爱同学，单曲循环")
	say(t, r, "播放我喜欢的音乐")
	*now = now.Add(30 * time.Second)
	before := r.Status()
	if before.Mode != One || before.Position != 30000 {
		t.Fatal(before)
	}
	for range 3 {
		finish(t, r, now)
		s := r.Status()
		if !s.Playing || s.Ended || s.Current != before.Current || s.Position != 0 || s.Next != before.Next {
			t.Fatal(s)
		}
	}
	say(t, r, "下一首")
	current(t, r, "泡沫")
	say(t, r, "播完这首就停")
	finish(t, r, now)
	if r.Status().Playing || !r.Status().Ended {
		t.Fatal("repeat ignored stop after this track")
	}
	say(t, r, "顺序播放")
	if r.Status().Playing || r.Status().Mode != Order {
		t.Fatal(r.Status())
	}
}
func TestLoopWrapsAndKeepsPermissions(t *testing.T) {
	r, now := demo(t)
	if e := r.Do(t.Context(), "mei", Action{Kind: "start", Source: "liked", Value: 8, Picked: true}); e != nil {
		t.Fatal(e)
	}
	current(t, r, "旅行的意义")
	say(t, r, "列表循环")
	if e := r.Do(t.Context(), "second", Action{Kind: "speak", Query: "下一首播放安河桥"}); e != nil {
		t.Fatal(e)
	}
	finish(t, r, now)
	current(t, r, "安河桥")
	if r.Status().Current.Owner != "second" {
		t.Fatal("wrong insertion owner")
	}
	finish(t, r, now)
	current(t, r, "晴天")
	if r.Status().Current.Owner != "mei" || !r.Status().Playing {
		t.Fatal("wrong playlist owner")
	}
	say(t, r, "下一首")
	current(t, r, "泡沫")
	say(t, r, "关闭列表循环")
	if e := r.Do(t.Context(), "mei", Action{Kind: "start", Source: "liked", Value: 8, Picked: true}); e != nil {
		t.Fatal(e)
	}
	finish(t, r, now)
	if r.Status().Playing || !r.Status().Ended || r.Status().Cycles {
		t.Fatal(r.Status())
	}
}
func TestModeNoPlaybackSideEffects(t *testing.T) {
	r, now := demo(t)
	d := &dummy{}
	r.device = d
	say(t, r, "播放我喜欢的音乐")
	*now = now.Add(time.Second * 5)
	say(t, r, "下一首播放成都")
	say(t, r, "下一首播放晴天")
	s := r.Status()
	say(t, r, "随机播放")
	after := r.Status()
	if !after.Playing || after.Current != s.Current || after.Position != s.Position || len(d.pushed) != 1 {
		t.Fatal(after)
	}
	q := r.Snapshot().Queue
	if !q.Next[0].Inserted || q.Next[0].Song.Title != "成都" || q.Next[1].Song.Title != "晴天" {
		t.Fatal("lost queue priorities")
	}
	if err := r.Do(t.Context(), "mei", Action{Kind: "mode", Query: "unknown"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := r.Do(t.Context(), "mei", Action{Kind: "mode", Query: Loop, Revision: s.Revision}); !errors.Is(err, ErrChanged) {
		t.Fatal("stale revision")
	}
	other, _ := demo(t)
	if other.Status().Mode != Order {
		t.Fatal("mode leaked between rooms")
	}
}
func TestLongShuffleAndRemoval(t *testing.T) {
	var list music.Collection
	for i := range 132 {
		list.Songs = append(list.Songs, music.Song{ID: fmt.Sprint(i)})
	}
	q := Queue{Mode: Shuffle}
	if err := q.replace(list, "one", 114, false); err != nil {
		t.Fatal(err)
	}
	if q.Current.Slot != 115 || len(q.Next) != 131 {
		t.Fatal("explicit starting track lost")
	}
	removed := q.Next[29].Slot
	q.remove(29)
	for range 3 {
		seen := map[int]bool{}
		for range 131 {
			if q.Current.Slot == removed || seen[q.Current.Slot] {
				t.Fatal("removed or duplicate", q.Current.Slot)
			}
			seen[q.Current.Slot] = true
			prev := q.Current.Slot
			q.nextRound()
			if e := q.forward(); e != nil || q.Current.Slot == prev {
				t.Fatal(e, "repeat at boundary")
			}
		}
	}
	if len(q.History) != maxHistory || len(q.Base) != 131 {
		t.Fatal("history overflow or rotation trimmed")
	}
	if e := q.setMode(Order); e != nil {
		t.Fatal(e)
	}
	prev := q.Current.Slot
	for _, it := range q.Next {
		if it.Slot <= prev || it.Slot == removed {
			t.Fatal("original order lost")
		}
		prev = it.Slot
	}
}
func TestRestoreAndPersistMode(t *testing.T) {
	f := filepath.Join(t.TempDir(), "queue.json")
	r, err := Open(music.Demo{}, nil, f)
	if err != nil {
		t.Fatal(err)
	}
	say(t, r, "随便放点音乐")
	say(t, r, "随机播放")
	saved := r.Snapshot()
	after, e := Open(music.Demo{}, nil, f)
	if e != nil {
		t.Fatal(e)
	}
	if after.Status().Playing || after.Status().Mode != Shuffle || !slices.Equal(after.Snapshot().Queue.Next, saved.Queue.Next) {
		t.Fatal("resume changed order or started playback")
	}
	q := Queue{Current: Item{Song: music.Sample(1)}, History: []Item{{Song: music.Sample(0)}}, Next: []Item{{Song: music.Sample(2), Inserted: true}, {Song: music.Sample(3)}}}
	q.restoreBase()
	if q.mode() != Order || len(q.Base) != 3 || q.Current.Slot != 2 || q.Next[0].Slot != 0 || q.Next[1].Slot != 3 {
		t.Fatal(q)
	}
}
