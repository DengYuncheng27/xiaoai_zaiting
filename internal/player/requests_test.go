package player

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/store"
)

// These requests go through the same parser and player as the Xiaomi listener.
func voiceSong(t *testing.T, r *Room, phrase string) {
	t.Helper()
	a, err := Interpret(phrase)
	if err == nil {
		err = r.Voice(t.Context(), "mei", a, 0)
	}
	if err != nil {
		t.Fatalf("%s: %v", phrase, err)
	}
}

func titles(items []Item) []string {
	var names []string
	for _, it := range items {
		names = append(names, it.Song.Title)
	}
	return names
}

func expectRecent(t *testing.T, r *Room, want ...string) {
	t.Helper()
	var got []string
	for _, s := range r.Recent("mei") {
		got = append(got, s.Title)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("recent: %v, want %v", got, want)
	}
}

func TestVoiceCorrectionReturnsToReservationsThenOriginal(t *testing.T) {
	r, now := demo(t)
	voiceSong(t, r, "播放每日推荐")
	original := r.Snapshot().Queue.Base
	voiceSong(t, r, "下一首放成都")
	voiceSong(t, r, "下一首放泡沫")
	voiceSong(t, r, "播放晴天")
	*now = now.Add(7 * time.Second)
	voiceSong(t, r, "播放稻香")
	*now = now.Add(14 * time.Second)
	voiceSong(t, r, "播放夜曲")
	q := r.Snapshot().Queue
	current(t, r, "夜曲")
	if !slices.Equal(titles(q.History), []string{"日落大道"}) || !slices.Equal(q.Base, original) {
		t.Fatal("correction changed playlist or kept wrong songs", titles(q.History))
	}
	expectRecent(t, r, "夜曲", "日落大道")
	if !slices.Equal(titles(q.Next[:3]), []string{"成都", "泡沫", "晚风"}) {
		t.Fatal(titles(q.Next))
	}
	for _, name := range []string{"成都", "泡沫", "晚风", "旅行的意义"} {
		finish(t, r, now)
		current(t, r, name)
	}
	for _, item := range r.Snapshot().Queue.Next {
		if item.Inserted || item.Song.Title == "泡沫" || item.Song.Title == "成都" || item.Song.Title == "晴天" {
			t.Fatal("played twice", item.Song.Title)
		}
	}
}
func TestCorrectionWindowAndPriorHistory(t *testing.T) {
	for _, tc := range []struct {
		elapsed time.Duration
		lag     int64
		replace bool
	}{
		{time.Second * 15, 0, true}, {time.Second*15 + time.Millisecond, 0, false}, {time.Second * 16, 1250, true},
	} {
		r, now := demo(t)
		say(t, r, "播放晴天")
		say(t, r, "播放每日推荐")
		say(t, r, "播放晴天")
		*now = now.Add(tc.elapsed)
		a, _ := Interpret("播放稻香")
		if err := r.Voice(t.Context(), "mei", a, tc.lag); err != nil {
			t.Fatal(err)
		}
		if tc.replace {
			expectRecent(t, r, "稻香", "日落大道", "晴天")
			say(t, r, "上一首")
			current(t, r, "日落大道")
		} else {
			expectRecent(t, r, "稻香", "晴天", "日落大道")
			say(t, r, "上一首")
			current(t, r, "晴天")
		}
	}
}
func TestCorrectionNeverDiscardsOthersOrReservations(t *testing.T) {
	r, now := demo(t)
	say(t, r, "播放我喜欢的音乐")
	say(t, r, "下一首放成都")
	finish(t, r, now)
	current(t, r, "成都")
	say(t, r, "播放花海")
	say(t, r, "下一首放夜曲")
	if err := r.Do(t.Context(), "other", Action{Kind: "play", Query: "7"}); err != nil {
		t.Fatal(err)
	}
	expectRecent(t, r, "花海", "成都", "晴天")
	say(t, r, "上一首")
	current(t, r, "花海")
	say(t, r, "上一首")
	current(t, r, "成都")
}
func TestFailedCorrectionKeepsQueueAndHistory(t *testing.T) {
	r, _ := demo(t)
	d := &dummy{}
	r.device = d
	say(t, r, "播放我喜欢的音乐")
	say(t, r, "下一首放成都")
	say(t, r, "播放夜曲")
	before := r.Snapshot()
	for _, phrase := range []string{"播放晚风", "播放无此歌曲甲乙丙"} {
		if err := r.Do(t.Context(), "mei", Action{Kind: "speak", Query: phrase}); err == nil {
			t.Fatal("expected failure")
		}
		if !reflect.DeepEqual(before, r.Snapshot()) || !r.Status().Playing {
			t.Fatalf("%s lost queue", phrase)
		}
		expectRecent(t, r, "夜曲", "晴天")
	}
	d.err = online.ErrNoAudio
	d.delivery.Interrupted = true
	if err := r.Do(t.Context(), "mei", Action{Kind: "play", Query: "14"}); !errors.Is(err, online.ErrNoAudio) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, r.Snapshot()) || r.Status().Playing {
		t.Fatal("interrupted replacement silently advanced")
	}
	expectRecent(t, r, "夜曲", "晴天")
}
func TestPromotedTrackOncePerRoundAndFreshListResets(t *testing.T) {
	r, now := demo(t)
	say(t, r, "播放我喜欢的音乐")
	base := r.Snapshot().Queue.Base
	say(t, r, "下一首放稻香")
	say(t, r, "下一首放成都")
	say(t, r, "下一首放稻香")
	say(t, r, "下一首放成都")
	for range 2 {
		if err := r.Do(t.Context(), "other", Action{Kind: "enqueue", Query: "2"}); err != nil {
			t.Fatal(err)
		}
	}
	if names := titles(r.Snapshot().Queue.Next); !slices.Equal(names[:3], []string{"稻香", "成都", "泡沫"}) || len(names) != len(base)-1 {
		t.Fatal(names)
	}
	say(t, r, "播放成都")
	say(t, r, "随机播放")
	say(t, r, "顺序播放")
	q := r.Snapshot().Queue
	if !slices.Equal(q.Base, base) || !slices.Equal(titles(q.Next), []string{"稻香", "泡沫", "七里香", "日落大道", "安河桥", "海阔天空", "旅行的意义"}) {
		t.Fatal(titles(q.Next))
	}
	say(t, r, "列表循环")
	for range len(q.Next) {
		finish(t, r, now)
	}
	finish(t, r, now)
	current(t, r, "晴天")
	if !slices.Equal(r.Snapshot().Queue.Next, base[1:]) {
		t.Fatal("promotions damaged the next round")
	}
	say(t, r, "下一首放安河桥")
	say(t, r, "播放成都")
	say(t, r, "播放每日推荐")
	q = r.Snapshot().Queue
	if q.Mode != Loop || len(q.Base) != 12 || len(q.Next) != 11 || len(q.History) != 0 || q.Current.From != "每日推荐" {
		t.Fatal("new playlist appended to old queue")
	}
}
func TestPersistedPlaylistSurvivesDaysAndPromotions(t *testing.T) {
	file := filepath.Join(t.TempDir(), "room.json")
	r, err := Open(music.Demo{}, nil, file)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r.now = func() time.Time { return now }
	say(t, r, "播放我喜欢的音乐")
	say(t, r, "下一首放成都")
	say(t, r, "播放夜曲")
	say(t, r, "播放稻香")
	now = now.Add(76 * time.Second)
	say(t, r, "暂停")
	before := r.Snapshot()
	now = now.Add(8 * 24 * time.Hour)
	r, err = Open(music.Demo{}, nil, file)
	if err != nil {
		t.Fatal(err)
	}
	r.now = func() time.Time { return now }
	if r.Status().Playing || before.Position != 76000 || !reflect.DeepEqual(r.Snapshot(), before) {
		t.Fatal("lost paused speaker state")
	}
	expectRecent(t, r, "稻香", "晴天")
	say(t, r, "继续播放")
	if r.Status().Position != 76000 {
		t.Fatal("lost position")
	}
	say(t, r, "播放光年之外")
	say(t, r, "随机播放")
	say(t, r, "顺序播放")
	finish(t, r, &now)
	current(t, r, "成都")
	finish(t, r, &now)
	current(t, r, "泡沫")
	if !slices.Equal(r.Snapshot().Queue.Base, before.Queue.Base) || slices.Contains(titles(r.Snapshot().Queue.Next), "稻香") {
		t.Fatal("lost stored playlist or replayed a promoted track")
	}
}
func TestLongSessionAndOneCopyPerBooking(t *testing.T) {
	var q Queue
	list := music.Collection{Name: "收藏", Songs: []music.Song{music.Sample(0), music.Sample(1), music.Sample(2), music.Sample(3)}}
	if err := q.replace(list, "test", 1, false); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 175; i++ {
		q.insert(Item{Owner: "test", Song: music.Song{ID: fmt.Sprintf("temp%d", i)}}, "play", false)
		q.insert(Item{Owner: "test", Song: music.Sample(3)}, "enqueue", false)
	}
	if len(q.History) != maxHistory || len(q.Base) != 4 || len(q.Promoted) != 1 || len(q.Next) != 2 {
		t.Fatal("a request grew the saved playlist or duplicated reservations")
	}
	for _, mode := range []string{Shuffle, Order} {
		if err := q.setMode(mode); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(titles(q.Next), []string{"日落大道", "泡沫"}) {
		t.Fatal("forgot anchor after history eviction", titles(q.Next))
	}
	if err := q.forward(); err != nil {
		t.Fatal(err)
	}
	if err := q.forward(); err != nil || q.Current.Song.Title != "泡沫" || q.HasNext() {
		t.Fatal("did not stop at the original end", err)
	}
}
func TestLegacyReceiptsAndRepeatedReservations(t *testing.T) {
	file := filepath.Join(t.TempDir(), "room.json")
	original := []Item{
		{Slot: 1, Song: music.Sample(0), Owner: "mei", From: "红心"},
		{Slot: 2, Song: music.Sample(1), Owner: "mei", From: "红心"},
		{Slot: 3, Song: music.Sample(2), Owner: "mei", From: "红心"},
		{Slot: 4, Song: music.Sample(3), Owner: "mei", From: "红心"},
	}
	booking := Item{Song: original[3].Song, Owner: "kid", Inserted: true, From: "点歌"}
	old := persisted{Snapshot: Snapshot{Queue: Queue{Base: original, Mode: Shuffle, Current: original[0], Next: []Item{booking, booking, original[2], original[3], original[1]}, DailyFor: "mei"}, Position: 76000}}
	if err := store.Save(file, old); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		r, err := Open(music.Demo{}, nil, file)
		if err != nil {
			t.Fatal(err)
		}
		q := r.Snapshot().Queue
		if r.Status().Playing || r.Status().Position != 76000 || q.DailyFor != "" || !slices.Equal(q.Base, original) || !slices.Equal(q.Next, []Item{booking, original[2], original[1]}) || !slices.Equal(q.Promoted, []string{"4"}) {
			t.Fatal("migration lost saved order", titles(q.Next))
		}
		r.Save()
	}
}
func TestFallbackWaitsForAllBookingsAndSkipsInserts(t *testing.T) {
	r, now := demo(t)
	say(t, r, "播放日落大道")
	say(t, r, "下一首放成都")
	say(t, r, "下一首放晚风")
	if len(r.Snapshot().Queue.Base) != 0 {
		t.Fatal("daily loaded before the last requested track")
	}
	for _, name := range []string{"成都", "晚风", "旅行的意义"} {
		finish(t, r, now)
		current(t, r, name)
	}
	q := r.Snapshot().Queue
	if q.DailyFor != "" || len(q.Base) != 12 || len(q.Next) != 8 {
		t.Fatal("bad first playlist", titles(q.Next))
	}
}
func TestFailedPlaylistChangeAndSameTitleVersions(t *testing.T) {
	r, _ := demo(t)
	say(t, r, "播放每日推荐")
	say(t, r, "下一首放夜曲")
	before := r.Snapshot()
	r.device = &dummy{err: errors.New("temporary error")}
	if err := r.Do(t.Context(), "mei", Action{Kind: "start", Source: "liked"}); err == nil || !reflect.DeepEqual(before, r.Snapshot()) {
		t.Fatal("failed list change replaced the queue")
	}
	q := before.Queue
	v := q.Next[2].Song
	v.ID = "another version"
	q.insert(Item{Song: v, Owner: "mei"}, "play", false)
	if q.Next[2].Song.Title != v.Title || q.Next[2].Song.ID == v.ID {
		t.Fatal("deduplicated a distinct recording")
	}
}

func TestLastTrackKeepsTheOriginalList(t *testing.T) {
	r, now := demo(t)
	if err := r.Do(t.Context(), "mei", Action{Kind: "start", Source: "liked", Picked: true, Value: 8}); err != nil {
		t.Fatal(err)
	}
	say(t, r, "播放成都")
	if r.Status().DailyAfter {
		t.Fatal("must not replace a remembered list with daily")
	}
	finish(t, r, now)
	if !r.Status().Ended || r.Status().Playing || len(r.Snapshot().Queue.Base) != 9 {
		t.Fatal("order mode should stop at the end")
	}
	say(t, r, "列表循环")
	say(t, r, "下一首")
	current(t, r, "晴天")
}
