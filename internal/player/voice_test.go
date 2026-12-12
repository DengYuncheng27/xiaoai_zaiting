package player

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"zaiting/internal/music"
	"zaiting/internal/online"
)

type rightsPlatform struct {
	testPlatform
	blocked  map[string]error
	requests []string
}

func (p *rightsPlatform) Resolve(_ context.Context, s music.Song) (string, error) {
	p.requests = append(p.requests, s.ID)
	if e := p.blocked[s.ID]; e != nil {
		return "", e
	}
	return "full", nil
}

// Record actual speaker operations separately from permission checks.
type voiceDevice struct {
	dummy
	services  *music.Services
	failOpen  map[string]bool
	interrupt bool
	released  int
}

func (d *voiceDevice) Push(ctx context.Context, it Item, pos int64, _ bool) (Delivery, error) {
	if _, e := d.services.Resolve(ctx, it.Song); e != nil {
		return Delivery{SourceFailed: true}, e
	}
	if d.failOpen[it.Song.ID] {
		return Delivery{SourceFailed: true}, errors.New("invalid audio")
	}
	d.pushed = append(d.pushed, it.Song.ID)
	if d.interrupt {
		return Delivery{Interrupted: true}, errors.New("speaker did not fetch")
	}
	return Delivery{Volume: 11, Offset: pos}, nil
}
func (d *voiceDevice) Release() { d.released++ }
func voiceRoom(t *testing.T) (*Room, *voiceDevice, *rightsPlatform, *rightsPlatform) {
	t.Helper()
	source := func(n string) *rightsPlatform {
		return &rightsPlatform{testPlatform: testPlatform{name: n}, blocked: map[string]error{}}
	}
	ne, qq := source(music.NetEase), source("qq")
	d := &voiceDevice{services: music.NewServices(music.NetEase, ne, qq), failOpen: map[string]bool{}}
	r, err := Open(d.services, d, filepath.Join(t.TempDir(), "room.json"))
	if err != nil {
		t.Fatal(err)
	}
	return r, d, ne, qq
}

func TestVoicePermissionFallbackKeepsManualPicksPinned(t *testing.T) {
	r, d, ne, qq := voiceRoom(t)
	qq.blocked["2"] = &music.NoFullTrack{Platform: "QQ 音乐", MayNeedMembership: true}
	err := r.Do(t.Context(), "mei", Action{Kind: "play", Provider: "qq", Query: "qq:2"})
	if !errors.Is(err, online.ErrNoAudio) || len(ne.requests) != 0 || r.Status().Problem == "" {
		t.Fatal("web pick changed platform", err)
	}
	voiceSong(t, r, "用QQ音乐播放赵雷的成都")
	st := r.Status()
	if !st.Playing || st.Problem != "" || !st.Current.Voice || st.Current.Song.ID != "2" || !slices.Equal(d.pushed, []string{"2"}) {
		t.Fatal(st, d.pushed)
	}
	if !slices.Equal(ne.requests, []string{"2"}) {
		t.Fatal("resolved a good link twice", ne.requests)
	}
	expectRecent(t, r, "成都")
}

func TestVoiceDeclinesWithoutChangingPlaybackOrBookings(t *testing.T) {
	r, d, ne, qq := voiceRoom(t)
	now := time.Unix(1700000000, 0)
	r.now = func() time.Time { return now }
	say(t, r, "播放每日推荐")
	voiceSong(t, r, "下一首放泡沫")
	old := r.Snapshot()
	ne.blocked["2"] = online.ErrTrial
	qq.blocked["2"] = online.ErrRestricted
	for _, phrase := range []string{"播放赵雷的成都", "下一首播放成都", "只播放成都", "播放一首完全不存在的不存在歌曲"} {
		voiceSong(t, r, phrase)
		st := r.Status()
		if st.Problem != "" || !st.Playing || st.Busy != "" || !reflect.DeepEqual(old, r.Snapshot()) || len(d.pushed) != 1 || d.released != 0 {
			t.Fatal("changed old playback", phrase, st, d.pushed)
		}
		run := r.Diagnostics("mei", false)[0]
		if run.State != "pass" || run.Error != "" || run.Steps[len(run.Steps)-1].Label != "未接管" {
			t.Fatal(run)
		}
	}
	expectRecent(t, r, "日落大道")
	d.status = Feedback{Playing: true, Foreign: true}
	now = now.Add(3 * time.Second)
	r.Tick(t.Context())
	if r.Status().Problem != "" || r.Status().Playing || d.released != 1 || !reflect.DeepEqual(old.Queue, r.Snapshot().Queue) {
		t.Fatal("native handoff treated as error", r.Status())
	}
}

func TestVoiceRechecksAQueuedTrackAfterRestart(t *testing.T) {
	r, d, ne, qq := voiceRoom(t)
	say(t, r, "播放每日推荐")
	voiceSong(t, r, "下一首用QQ音乐放赵雷的成都")
	before := r.Snapshot().Queue
	if !before.Next[0].Voice || before.Next[0].Song.ID != "qq:2" {
		t.Fatal("lost booking policy")
	}
	// On restart there is no outstanding in-memory URL.
	qq.blocked["2"] = online.ErrTrial
	d.services = music.NewServices(music.NetEase, ne, qq)
	recovered, err := Open(d.services, d, r.path)
	if err != nil || recovered.Status().Playing {
		t.Fatal(err)
	}
	say(t, recovered, "下一首")
	if it := recovered.Status().Current; it.Song.ID != "2" || it.From != "预约播放" || !it.Voice {
		t.Fatal(it)
	}
	say(t, recovered, "下一首")
	if now := recovered.Snapshot().Queue; now.Current.Song.ID != before.Next[1].Song.ID || !slices.Equal(now.Base, before.Base) {
		t.Fatal("replaced playlist")
	}
}

func TestVoiceListRetriesSameSongBeforeSkippingAndKeepsSource(t *testing.T) {
	r, d, ne, qq := voiceRoom(t)
	qq.blocked["4"] = online.ErrTrial
	qq.blocked["5"] = online.ErrNoAudio
	ne.blocked["5"] = online.ErrRestricted
	voiceSong(t, r, "播放QQ音乐的每日推荐")
	q := r.Snapshot().Queue
	if q.Current.Song.ID != "4" || q.Current.Slot != 1 || q.Base[0].Song.ID != "qq:4" || q.Next[0].Song.ID != "qq:5" || !q.Next[0].Voice {
		t.Fatal("lost list or wrong source", q.Current)
	}
	// Automatic end of track must retain the same policy and skip the
	// unavailable track after checking both sources.
	now := r.now().Add(6 * time.Minute)
	r.now = func() time.Time { return now }
	r.Tick(t.Context())
	if !slices.Equal(d.pushed, []string{"4", "qq:7"}) || r.Status().Problem != "" || !r.Status().Playing {
		t.Fatal("failed playlist continuation", d.pushed, r.Status())
	}
	expectRecent(t, r, "旅行的意义", "日落大道")
}

func TestVoiceFailedMP3CanRetryButADeviceFailureCannot(t *testing.T) {
	r, d, ne, qq := voiceRoom(t)
	d.failOpen["qq:2"] = true
	voiceSong(t, r, "用QQ音乐播放赵雷的成都")
	if !slices.Equal(d.pushed, []string{"2"}) || r.Status().Current.Song.ID != "2" {
		t.Fatal("wrong source after CDN failure", d.pushed)
	}
	d.failOpen["qq:3"] = true
	d.failOpen["3"] = true
	voiceSong(t, r, "播放泡沫")
	if r.Status().Current.Song.ID != "2" || len(d.pushed) != 1 || r.Status().Problem != "" {
		t.Fatal("bad MP3 interrupted old song", r.Status())
	}
	d.interrupt = true
	old := len(ne.requests)
	a, _ := Interpret("用QQ音乐播放周杰伦的晴天")
	e := r.Voice(t.Context(), "mei", a, 0)
	if e == nil || r.Status().Problem == "" || len(ne.requests) != old || !slices.Equal(d.pushed, []string{"2", "qq:1"}) || len(qq.requests) == 0 || d.released != 1 {
		t.Fatal("masked a speaker failure or retried after control", d.pushed, e)
	}
}

func TestVoiceCannotSwitchSourceDuringSeekOrPartialResume(t *testing.T) {
	r, d, ne, qq := voiceRoom(t)
	voiceSong(t, r, "用QQ音乐播放赵雷的成都")
	say(t, r, "暂停")
	if err := r.Do(t.Context(), "mei", Action{Kind: "seek", Value: 62000}); err != nil {
		t.Fatal(err)
	}
	qq.blocked["2"] = online.ErrTrial
	voiceSong(t, r, "继续播放")
	if len(ne.requests) != 0 || r.Status().Position != 62000 || r.Status().Playing || r.Status().Problem != "" || len(d.pushed) != 1 {
		t.Fatal("changed partial stream on resume", r.Status())
	}
}

func TestVoiceFallbackPromotesTheMatchingRecordingOnlyForThisRound(t *testing.T) {
	r, _, _, qq := voiceRoom(t)
	say(t, r, "播放QQ音乐的每日推荐")
	qq.blocked["5"] = online.ErrRestricted
	voiceSong(t, r, "用QQ音乐播放陈婧霏的晚风")
	q := r.Snapshot().Queue
	if q.Current.Song.ID != "5" || q.Next[0].Song.ID != "qq:7" || q.Base[1].Song.ID != "qq:5" || !slices.Contains(q.Promoted, "qq:5") {
		t.Fatal("duplicate or damaged playlist", q.Current, q.Next[0], q.Promoted)
	}
	if err := q.setMode(Shuffle); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(q.Next, func(it Item) bool { return it.Song.ID == "qq:5" }) {
		t.Fatal("duplicate came back on shuffle")
	}
	if err := q.setMode(Loop); err != nil {
		t.Fatal(err)
	}
	q.Next = nil
	q.nextRound()
	if !slices.ContainsFunc(q.Next, func(it Item) bool { return it.Song.ID == "qq:5" }) {
		t.Fatal("removed source from next round")
	}
}
