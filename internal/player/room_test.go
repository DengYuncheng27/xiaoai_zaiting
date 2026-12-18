package player

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
	"zaiting/internal/music"
	"zaiting/internal/online"
)

func demo(t *testing.T) (*Room, *time.Time) {
	t.Helper()
	r, err := Open(music.Demo{}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Unix(1000000, 0)
	r.now = func() time.Time { return clock }
	return r, &clock
}
func say(t *testing.T, r *Room, q string) {
	t.Helper()
	if err := r.Do(t.Context(), "mei", Action{Kind: "speak", Query: q}); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}
func TestNamedPlaylistAndFailedRequest(t *testing.T) {
	r, _ := demo(t)
	say(t, r, "播放歌单傍晚的散步")
	current(t, r, "晚风")
	old := r.Status()
	if err := r.Do(t.Context(), "mei", Action{Kind: "speak", Query: "播放找不到的歌名"}); err == nil {
		t.Fatal("missing song")
	}
	now := r.Status()
	if old.Revision != now.Revision || old.Current != now.Current || !now.Playing {
		t.Fatal("unmatched request disrupted the old session")
	}
}
func TestQueueRestartsWithOwner(t *testing.T) {
	file := filepath.Join(t.TempDir(), "speaker.json")
	p, e := Open(music.Demo{}, nil, file)
	if e != nil {
		t.Fatal(e)
	}
	say(t, p, "播放我喜欢的音乐")
	if e = p.Do(t.Context(), "other", Action{Kind: "enqueue", Query: "2"}); e != nil {
		t.Fatal(e)
	}
	say(t, p, "暂停")
	recovered, e := Open(music.Demo{}, nil, file)
	if e != nil {
		t.Fatal(e)
	}
	if recovered.Status().Playing {
		t.Fatal("restart caused unsolicited audio")
	}
	say(t, recovered, "下一首")
	current(t, recovered, "成都")
	if recovered.Status().Current.Owner != "other" {
		t.Fatal("queued song lost account")
	}
	say(t, recovered, "下一首")
	current(t, recovered, "泡沫")
	if recovered.Status().Current.Owner != "mei" {
		t.Fatal("did not return to playlist account")
	}
	if s := recovered.Recent("mei"); len(s) != 2 {
		t.Fatal("lost recent plays", s)
	}
}
func current(t *testing.T, r *Room, title string) {
	t.Helper()
	if got := r.Status().Current.Song.Title; got != title {
		t.Fatalf("got %q, expected %q", got, title)
	}
}
func finish(t *testing.T, r *Room, clock *time.Time) {
	t.Helper()
	*clock = clock.Add(10 * time.Minute)
	r.Tick(t.Context())
}
func TestDailyRequestQueue(t *testing.T) {
	r, now := demo(t)
	say(t, r, "小爱同学，播放每日推荐。")
	current(t, r, "日落大道")
	say(t, r, "播放邓紫棋的泡沫")
	current(t, r, "泡沫")
	finish(t, r, now)
	current(t, r, "晚风")
	say(t, r, "下一首播放成都")
	say(t, r, "下一首放周杰伦的晴天")
	current(t, r, "晚风")
	finish(t, r, now)
	current(t, r, "成都")
	say(t, r, "换一首")
	current(t, r, "晴天")
	say(t, r, "上一首")
	current(t, r, "成都")
	say(t, r, "下一首")
	current(t, r, "晴天")
	finish(t, r, now)
	current(t, r, "旅行的意义")
}
func TestPersonalRequests(t *testing.T) {
	r, now := demo(t)
	say(t, r, "播放晴天")
	current(t, r, "晴天")
	if !r.Status().DailyAfter {
		t.Fatal("no continuation")
	}
	finish(t, r, now)
	current(t, r, "日落大道")
	say(t, r, "播放我喜欢的音乐")
	current(t, r, "晴天")
	say(t, r, "只播放成都")
	current(t, r, "成都")
	finish(t, r, now)
	if !r.Status().Ended || r.Status().Playing {
		t.Fatal("should stop")
	}
	say(t, r, "下一首")
	current(t, r, "泡沫")
	say(t, r, "播放周杰伦的歌")
	current(t, r, "晴天")
	say(t, r, "下一首")
	current(t, r, "稻香")
	say(t, r, "只播放这一首")
	finish(t, r, now)
	if r.Status().Playing {
		t.Fatal("only one")
	}
}
func TestOriginalNextDedup(t *testing.T) {
	r, now := demo(t)
	say(t, r, "播放每日推荐")
	say(t, r, "播放晚风")
	finish(t, r, now)
	current(t, r, "旅行的意义")
}
func TestLongPauseAndRestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "room.json")
	r, err := Open(music.Demo{}, nil, file)
	if err != nil {
		t.Fatal(err)
	}
	say(t, r, "播放每日推荐")
	if err := r.Do(t.Context(), "mei", Action{Kind: "seek", Value: 131000}); err != nil {
		t.Fatal(err)
	}
	say(t, r, "暂停")
	p := r.Status().Position
	if p < 131000 || p > 132000 {
		t.Fatal(p)
	}
	other, err := Open(music.Demo{}, nil, file)
	if err != nil {
		t.Fatal(err)
	}
	other.now = func() time.Time { return time.Now().Add(2 * 24 * time.Hour) }
	if other.Status().Playing || p != other.Status().Position {
		t.Fatal("cold start changed the session")
	}
	say(t, other, "继续播放")
	if other.Status().Position < p || !other.Status().Playing {
		t.Fatal("bad resume")
	}
	say(t, other, "下一首")
	current(t, other, "晚风")
}
func TestIndependentUsersAndSpeakers(t *testing.T) {
	r, _ := demo(t)
	second, _ := demo(t)
	say(t, r, "播放我喜欢的音乐")
	say(t, second, "播放每日推荐")
	if err := r.Do(t.Context(), "other", Action{Kind: "play", Query: "2"}); err != nil {
		t.Fatal(err)
	}
	if r.Status().Current.Owner != "other" {
		t.Fatal("wrong owner")
	}
	say(t, r, "下一首")
	if r.Status().Current.Owner != "mei" {
		t.Fatal("lost queue owner")
	}
	current(t, r, "泡沫")
	current(t, second, "日落大道")
	if len(r.Recent("other")) != 1 {
		t.Fatal("history crossed members")
	}
}
func TestUnrelatedSpeech(t *testing.T) {
	for _, q := range []string{"关掉闹钟", "打开空调", "明天天气怎么样", "放新闻", "播放睡前故事", "今天天气好晴天", "音量调到四十"} {
		if a, e := Interpret(q); e == nil {
			t.Errorf("misread %q as %#v", q, a)
		}
	}
}

type dummy struct {
	err      error
	delivery Delivery
	status   Feedback
	pushed   []string
}

func (d *dummy) Push(_ context.Context, it Item, at int64, _ bool) (Delivery, error) {
	d.pushed = append(d.pushed, it.Song.ID)
	if it.Song.ID == "5" {
		return Delivery{}, online.ErrTrial
	}
	return d.delivery, d.err
}
func (d *dummy) Pause(context.Context) error              { return d.err }
func (d *dummy) Volume(context.Context, int) error        { return d.err }
func (d *dummy) Report(context.Context) (Feedback, error) { return d.status, d.err }
func (d *dummy) Release()                                 {}
func TestDeliveryFailureNeverPretendsToPlay(t *testing.T) {
	r, now := demo(t)
	d := &dummy{err: errors.New("no connection")}
	r.device = d
	if err := r.Do(t.Context(), "mei", Action{Kind: "start", Source: "daily"}); err == nil || r.Status().Playing {
		t.Fatal("fake playing")
	}
	d.err = nil
	say(t, r, "播放每日推荐")
	*now = now.Add(4*time.Minute + 23*time.Second)
	r.Tick(t.Context())
	current(t, r, "旅行的意义") // 晚风 is a trial
	d.err = errors.New("timeout")
	d.delivery.Interrupted = true
	if err := r.Do(t.Context(), "mei", Action{Kind: "seek", Value: 60000}); err == nil || r.Status().Playing {
		t.Fatal("expected paused after failed handoff")
	}
	if r.Status().Position == 60000 {
		t.Fatal("failed seek changed the timeline")
	}
}
func TestStaleQueueDoesNotJump(t *testing.T) {
	r, _ := demo(t)
	say(t, r, "播放周杰伦的歌")
	before := r.Status()
	say(t, r, "下一首播放成都")
	if err := r.Do(t.Context(), "mei", Action{Kind: "jump", Revision: before.Revision, Value: 1}); err != ErrChanged {
		t.Fatal(err)
	}
	current(t, r, "晴天")
}
func TestMetadataLessFinish(t *testing.T) {
	r, now := demo(t)
	d := &dummy{status: Feedback{Paused: true, Position: -1}}
	r.device = d
	say(t, r, "播放每日推荐")
	finish(t, r, now)
	current(t, r, "旅行的意义")
	if !r.Status().Estimated {
		t.Fatal("shows a false precision")
	}
	*now = now.Add(30 * time.Second)
	r.Tick(t.Context())
	*now = now.Add(3 * time.Second)
	r.Tick(t.Context())
	if r.Status().Playing {
		t.Fatal("manual pause advanced the queue")
	}
	current(t, r, "旅行的意义")
}
func TestRecentSurvivesListChanges(t *testing.T) {
	r, _ := demo(t)
	say(t, r, "播放成都")
	say(t, r, "播放周杰伦的歌")
	history := r.Recent("mei")
	if len(history) != 2 || history[1].Title != "成都" {
		t.Fatal("lost history")
	}
	if len(r.Recent("another")) != 0 {
		t.Fatal("leaked a personal history")
	}
}
func TestPersistNoticeAndRecovery(t *testing.T) {
	r, _ := demo(t)
	var saveErr error
	r.save = func(string, any) error { return saveErr }

	saveErr = os.ErrPermission
	r.Save()
	if got := r.Status().Problem; got != "进度无法保存，请检查数据目录的写入权限" {
		t.Fatalf("permission notice = %q", got)
	}

	saveErr = nil
	r.Save()
	if got := r.Status().Problem; got != "" {
		t.Fatalf("expected save recovery to clear notice, got %q", got)
	}

	saveErr = errors.New("io failed")
	r.Save()
	if got := r.Status().Problem; got != "进度无法保存，请检查数据目录状态" {
		t.Fatalf("generic save notice = %q", got)
	}

	r.Notice("其他播放提示")
	saveErr = nil
	r.Save()
	if got := r.Status().Problem; got != "其他播放提示" {
		t.Fatalf("save recovery cleared unrelated notice: %q", got)
	}
}
