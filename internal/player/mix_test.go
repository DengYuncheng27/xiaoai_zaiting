package player

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"zaiting/internal/music"
	"zaiting/internal/online"
)

func TestMixPhrases(t *testing.T) {
	for _, phrase := range []string{"随便听听", "小爱同学，随便放点音乐。", "随便来点歌", "随便放一首歌", "随便播点音乐", "播放音乐", "来点好听的歌", "来点歌", "随便播播", "用网易云音乐随便听听"} {
		if a, e := Interpret(phrase); e != nil || a.Kind != "start" || a.Source != "mix" {
			t.Errorf("missed %s: %+v %v", phrase, a, e)
		}
	}
	for _, phrase := range []string{"播放每日推荐", "播放网易云每日推荐", "听日推", "用QQ音乐播放每日推荐"} {
		if a, e := Interpret(phrase); e != nil || a.Source != "daily" {
			t.Fatal(phrase, a, e)
		}
	}
	if a, e := Interpret("随机播放"); e != nil || a.Kind != "mode" || a.Query != Shuffle {
		t.Fatal("changed shuffle", a, e)
	}
}
func TestVoiceMixBookingsAndBoundedContinuation(t *testing.T) {
	r, now := demo(t)
	voiceSong(t, r, "随便听听")
	q := r.Snapshot().Queue
	if len(q.Base) != 10 || len(q.Next) != 9 || q.Current.Fresh || !q.Current.Voice || q.Current.From != "随便听听" {
		t.Fatal(q)
	}
	for i, it := range q.Base {
		if it.Fresh != slices.Contains([]int{2, 5, 8}, i) {
			t.Fatal("mix ratio", i, it)
		}
	}
	// Neither of these tracks can be in the demo's likes or daily list.
	voiceSong(t, r, "下一首放夜曲")
	voiceSong(t, r, "播放小半")
	current(t, r, "小半")
	if r.Status().MixProvider != music.NetEase {
		t.Fatal("radio lost during a voice request")
	}
	finish(t, r, now)
	current(t, r, "夜曲")
	finish(t, r, now)
	if r.Status().Current != q.Base[1] {
		t.Fatal("lost original queue", r.Status().Current)
	}
	for r.Status().Next > 0 {
		finish(t, r, now)
	}
	last := r.Status().Current
	if !r.Snapshot().Queue.HasNext() || !r.Status().Cycles {
		t.Fatal("dead next control at batch boundary")
	}
	finish(t, r, now)
	q = r.Snapshot().Queue
	if !r.Status().Playing || len(q.Next) != 9 || q.Current.Fresh || last.Song.ID == q.Current.Song.ID || !q.Current.Voice {
		t.Fatal("bad rollover", q)
	}
	say(t, r, "上一首")
	if r.Status().Current.Song.ID != last.Song.ID {
		t.Fatal("lost back history")
	}
	say(t, r, "下一首")
	for range 66 {
		finish(t, r, now)
	}
	q = r.Snapshot().Queue
	if len(q.History) != maxHistory || len(q.Base) != 10 || len(r.Recent("mei")) > maxHistory {
		t.Fatal("unbounded mix")
	}
	say(t, r, "播完这首就停")
	finish(t, r, now)
	if r.Status().Playing || !r.Status().Ended {
		t.Fatal("ignored explicit ending")
	}
	say(t, r, "播放每日推荐")
	if r.Status().MixProvider != "" || r.Snapshot().Queue.mixing() || len(r.Snapshot().Queue.Base) != 12 {
		t.Fatal("daily did not replace mix")
	}
}

func TestMixProviderFollowsTheQueue(t *testing.T) {
	q := Queue{Current: Item{Inserted: true, Song: music.Song{Source: music.NetEase}}}
	if q.mixProvider() != "" {
		t.Fatal("standalone song reported as a station")
	}
	q.Base = []Item{{Choice: music.Choice{Reason: "熟歌"}, Song: music.Song{Source: "qq"}}}
	if got := q.mixProvider(); got != "qq" {
		t.Fatalf("got %q during cross-provider request", got)
	}
}

func TestMixSkipKeepsBookingsAndCount(t *testing.T) {
	r, now := demo(t)
	say(t, r, "随便听听")
	q := r.Snapshot().Queue
	for range 2 {
		finish(t, r, now)
	}
	if !r.Status().Current.Fresh {
		t.Fatal("expected a recommendation")
	}
	say(t, r, "下一首")
	for range 2 {
		finish(t, r, now)
	}
	if !r.Status().Current.Fresh {
		t.Fatal("expected second recommendation")
	}
	say(t, r, "下一首放夜曲")
	say(t, r, "下一首")
	current(t, r, "夜曲")
	after := r.Snapshot().Queue
	if len(after.Next) != 4 || after.Next[3] != q.Base[8] || after.Next[2] != q.Base[9] || !slices.Equal(after.Base, q.Base) {
		t.Fatal("lost booking or changed composition", after.Next)
	}
}

func TestDeferredPickKeepsBreathingRoom(t *testing.T) {
	r, _ := demo(t)
	say(t, r, "随便听听")
	q := r.Snapshot().Queue
	q.Current, q.Next = q.Base[2], slices.Clone(q.Base[3:])
	q.SkippedPicks = 1
	q.tuneMix(true)
	if q.Next[2] != q.Base[6] || q.Next[3] != q.Base[5] || q.Next[4].Fresh || q.Next[5] != q.Base[8] {
		t.Fatal("deferred pick bumped up against the next discovery", q.Next)
	}
}

type offlineMix struct{ music.Demo }

func (offlineMix) Browse(context.Context, string, string, string) (music.Collection, error) {
	return music.Collection{}, errors.New("unavailable")
}

func TestMixDoesNotTakeOverWhenOfflineAndRestartsPaused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mix.json")
	r, e := Open(music.Demo{}, nil, path)
	if e != nil {
		t.Fatal(e)
	}
	say(t, r, "随便听听")
	say(t, r, "下一首")
	say(t, r, "暂停")
	before := r.Snapshot()
	r.lib = offlineMix{}
	voiceSong(t, r, "随便听听")
	if r.Status().Problem != "" || !reflect.DeepEqual(before, r.Snapshot()) {
		t.Fatal("offline request displaced queue")
	}
	restored, e := Open(music.Demo{}, nil, path)
	if e != nil || restored.Status().Playing || !reflect.DeepEqual(before, restored.Snapshot()) {
		t.Fatal("lost mix after restart", e)
	}
}

func TestMixBrowserStartSkipsTrial(t *testing.T) {
	r, _ := demo(t)
	d := &firstTrial{}
	r.device = d
	if e := r.Do(t.Context(), "mei", Action{Kind: "start", Source: "mix"}); e != nil {
		t.Fatal(e)
	}
	if d.count != 2 || r.Status().Current.Slot != 2 || len(r.Recent("mei")) != 1 {
		t.Fatal("trial entered recent plays")
	}
}

type firstTrial struct {
	dummy
	count int
}

func (d *firstTrial) Push(context.Context, Item, int64, bool) (Delivery, error) {
	d.count++
	if d.count == 1 {
		return Delivery{}, online.ErrTrial
	}
	return Delivery{}, nil
}

func TestMixConditionalShuffle(t *testing.T) {
	r, now := demo(t)
	say(t, r, "随机播放")
	say(t, r, "随便听听")
	q := r.Snapshot().Queue
	if q.mode() != Shuffle || q.Current.Slot != 1 || q.Current.Fresh || !slices.Equal(q.Next, q.Base[1:]) {
		t.Fatal("double-shuffled opener")
	}
	say(t, r, "单曲循环")
	finish(t, r, now)
	if r.Status().Current.Song.ID != q.Current.Song.ID {
		t.Fatal("explicit repeat ignored")
	}
}
