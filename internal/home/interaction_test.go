package home

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"zaiting/internal/music"
	"zaiting/internal/player"
	"zaiting/internal/xiaomi"
)

func TestVolumeInConversation(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		phrases []string
		want    string
	}{
		{[]string{"小爱同学，音量调到四十"}, "volume"},
		{[]string{"帮我把声音调小一点"}, "volume"},
		{[]string{"声音放小一点点"}, "volume"},
		{[]string{"减小点音量"}, "volume"},
		{[]string{"音量调到30", "先暂停"}, "pause"},
		{[]string{"暂停音乐", "再大点声"}, "pause"},
		{[]string{"调高音量", "调低音量", "停止播放音乐"}, "stop"},
		{[]string{"下一首歌", "音量调到三十"}, "next"},
		{[]string{"播放下一首歌"}, "next"},
		{[]string{"上一首歌"}, "previous"},
		{[]string{"下一首歌放晴天"}, "enqueue"},
		{[]string{"接着播放"}, "resume"},
		{[]string{"播放声音小一点"}, "play"},
		{[]string{"放新闻", "声音小一点"}, ""},
		{[]string{"声音小一点", "播放晴天"}, "volume"},
		{[]string{"音量调到零"}, ""},
	} {
		records := make([]xiaomi.Record, len(tc.phrases))
		for i, q := range tc.phrases {
			records[i] = xiaomi.Record{Time: now.UnixMilli() - int64(500*i), Query: q}
		}
		v := cursor{initialised: true}
		got := v.take(records, now)
		if tc.want == "" && len(got) == 0 {
			continue
		}
		if len(got) != 1 || got[0].volume != (tc.want == "volume") || !got[0].volume && got[0].action.Kind != tc.want {
			t.Error(tc.phrases, got, tc.want)
		}
		if len(v.take(records, now)) > 0 {
			t.Fatal("replayed command")
		}
	}
}

func TestNewStopCancelsSlowSearchBeforeHandlingTheNextTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var wg sync.WaitGroup
		turns := make(chan []heard)
		var got []string
		wg.Go(func() {
			processVoice(ctx, turns, func(c context.Context, h heard) error {
				got = append(got, h.action.Kind)
				if h.action.Kind == "start" {
					select {
					case <-c.Done():
						if !errors.Is(context.Cause(c), player.ErrVoiceStopped) {
							t.Error("wrong reason")
						}
					case <-time.After(10 * time.Second):
						t.Error("listener waited for slow search")
					}
				}
				return nil
			})
		})
		start := time.Now()
		turns <- []heard{{action: player.Action{Kind: "start"}}, {action: player.Action{Kind: "enqueue"}}}
		synctest.Wait()
		turns <- []heard{{action: player.Action{Kind: "pause"}}}
		synctest.Wait()
		turns <- []heard{{action: player.Action{Kind: "play"}}, {action: player.Action{Kind: "enqueue"}}}
		synctest.Wait()
		cancel()
		wg.Wait()
		if time.Since(start) > time.Second || !slices.Equal(got, []string{"start", "pause", "play", "enqueue"}) {
			t.Fatal(got)
		}
	})
}

func TestListenerShutdownDrainsCurrentWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		turns := make(chan []heard)
		var wg sync.WaitGroup
		var exited bool
		wg.Go(func() {
			processVoice(ctx, turns, func(c context.Context, h heard) error {
				<-c.Done()
				time.Sleep(50 * time.Millisecond)
				exited = true
				return c.Err()
			})
		})
		turns <- []heard{{action: player.Action{Kind: "play"}}}
		synctest.Wait()
		cancel()
		wg.Wait()
		if !exited {
			t.Fatal("work survived a disabled speaker")
		}
	})
}

type voiceOutput struct {
	calls    []string
	wait     bool
	lateOK   bool
	feedback player.Feedback
}

func (d *voiceOutput) BeginVoice(ctx context.Context) (context.Context, func()) {
	d.calls = append(d.calls, "quiet")
	return ctx, func() { d.calls = append(d.calls, "release") }
}
func (d *voiceOutput) Push(ctx context.Context, it player.Item, ms int64, replace bool) (player.Delivery, error) {
	d.calls = append(d.calls, "push")
	if d.wait {
		<-ctx.Done()
		if !d.lateOK {
			return player.Delivery{Interrupted: true}, ctx.Err()
		}
	}
	d.feedback = player.Feedback{Playing: true, Position: -1, Volume: 33}
	return player.Delivery{Offset: ms, Volume: 33}, nil
}
func (d *voiceOutput) Pause(ctx context.Context) error {
	if ctx.Err() == nil {
		d.calls = append(d.calls, "pause")
	}
	return ctx.Err()
}
func (d *voiceOutput) Release() { d.calls = append(d.calls, "drop") }
func (d *voiceOutput) Volume(context.Context, int) error {
	d.calls = append(d.calls, "volume")
	return nil
}
func (d *voiceOutput) Report(context.Context) (player.Feedback, error) {
	return d.feedback, nil
}

func TestSpeechFromRecordToSpeaker(t *testing.T) {
	for _, scenario := range []string{"volume", "wake before volume", "pause during handoff", "late success", "group"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, output := speaker{ID: "listener", Voice: true}, &voiceOutput{}
				r, err := player.Open(music.Demo{}, output, "")
				if err != nil {
					t.Fatal(err)
				}
				app := &App{speakers: []speaker{d}}
				group := &voiceOutput{}
				if scenario == "group" {
					app.group = &playGroup{members: []string{"other", d.ID}, room: player.Shared(music.Demo{}, group, r.Snapshot())}
				}
				turns := make(chan []heard)
				ctx, cancel := context.WithCancel(t.Context())
				var wg sync.WaitGroup
				wg.Go(func() {
					processVoice(ctx, turns, func(c context.Context, h heard) error {
						err := app.voiceAction(c, d, r, "test", h)
						if err != nil {
							t.Error(err)
						}
						return err
					})
				})
				defer wg.Wait()
				defer cancel()
				v := cursor{initialised: true}
				speak := func(query string) {
					time.Sleep(100 * time.Millisecond)
					turns <- v.take([]xiaomi.Record{{Time: time.Now().UnixMilli(), Query: query}}, time.Now())
					synctest.Wait()
				}
				speak("小爱同学，播放我喜欢的音乐")
				if scenario == "group" {
					speak("把声音调小点")
					if !slices.Equal(output.calls, []string{"quiet", "release"}) || !slices.Equal(group.calls, []string{"push"}) ||
						!app.group.room.Status().Playing || r.Status().Playing {
						t.Fatal("wrong speaker was controlled", output.calls, group.calls)
					}
					return
				}
				before := r.Status()
				if !before.Playing || !slices.Equal(output.calls, []string{"quiet", "push", "release"}) {
					t.Fatal(before, output.calls)
				}
				output.calls = nil
				time.Sleep(10 * time.Second)
				if scenario == "wake before volume" {
					output.feedback = player.Feedback{Padded: true, Position: -1, Volume: 33}
					r.Tick(t.Context())
					frozen := r.Status().Position
					time.Sleep(1620 * time.Millisecond)
					speak("声音放小一点点")
					output.feedback.Volume = 23
					for range 5 {
						time.Sleep(600 * time.Millisecond)
						r.Tick(t.Context())
					}
					if !slices.Equal(output.calls, []string{"push"}) || !r.Status().Playing ||
						r.Status().Current != before.Current || r.Status().Position < frozen {
						t.Fatal(output.calls, r.Status())
					}
					return
				}
				if scenario == "volume" {
					output.feedback = player.Feedback{Paused: true, Position: 9876, Volume: 33}
					speak("小爱，音量调到三十三")
					for range 4 {
						time.Sleep(600 * time.Millisecond)
						r.Tick(t.Context())
					}
					if !slices.Equal(output.calls, []string{"push"}) || !r.Status().Playing || r.Status().Current != before.Current {
						t.Fatal(output.calls, r.Status())
					}
					return
				}
				output.wait = true
				output.lateOK = scenario == "late success"
				speak("播放成都")
				speak("暂停一下音乐")
				st := r.Status()
				if !slices.Equal(output.calls, []string{"quiet", "push", "pause", "drop", "release"}) ||
					st.Playing || st.Problem != "" || st.Current != before.Current || st.Revision != before.Revision || len(r.Recent("test")) != 1 {
					t.Fatal("late URL overrode pause", output.calls, st)
				}
			})
		})
	}
}
