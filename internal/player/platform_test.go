package player

import (
	"context"
	"path/filepath"
	"testing"
	"zaiting/internal/music"
	"zaiting/internal/online"
)

func TestExplicitMusicPlatform(t *testing.T) {
	for _, tc := range []struct{ phrase, provider, kind, source, title, artist string }{
		{"小爱同学，用QQ音乐播放周杰伦的晴天", "qq", "play", "request", "晴天", "周杰伦"},
		{"播放 Q Q 音乐上的晴天", "qq", "play", "request", "晴天", ""},
		{"下一首用扣扣音乐放周杰伦的晴天", "qq", "enqueue", "request", "晴天", "周杰伦"},
		{"播放网易云的每日推荐", "netease", "start", "daily", "", ""},
		{"播放qq音乐我喜欢的歌", "qq", "start", "liked", "", ""},
		{"用QQ音乐随便放点音乐", "qq", "start", "mix", "", ""},
		{"播放QQ音乐的歌单夜跑", "qq", "start", "named", "夜跑", ""},
		{"用网易云音乐播放邓紫棋的泡沫", "netease", "play", "request", "泡沫", "邓紫棋"},
		{"随便放点音乐", "", "start", "mix", "", ""},
		{"播放周杰伦的晴天", "", "play", "request", "晴天", "周杰伦"},
		{"播放周杰伦的QQ音乐回忆", "", "play", "request", "QQ音乐回忆", "周杰伦"},
	} {
		got, e := Interpret(tc.phrase)
		if e != nil || got.Provider != tc.provider || got.Kind != tc.kind || got.Source != tc.source || got.Query != tc.title || got.Artist != tc.artist {
			t.Errorf("%s: %+v %v", tc.phrase, got, e)
		}
	}
}

type testPlatform struct {
	music.Demo
	name string
}

func (p testPlatform) Name() string                                        { return p.name }
func (p testPlatform) Label() string                                       { return p.name }
func (p testPlatform) Account() online.Account                             { return online.Account{Linked: true} }
func (p testPlatform) Resolve(context.Context, music.Song) (string, error) { return "audio", nil }

func TestMixedQueueRestore(t *testing.T) {
	lib := music.NewServices("", testPlatform{name: "netease"}, testPlatform{name: "qq"})
	file := filepath.Join(t.TempDir(), "room.json")
	r, err := Open(lib, nil, file)
	if err != nil {
		t.Fatal(err)
	}
	say(t, r, "随便放点音乐")
	next := r.Snapshot().Queue.Next[0].Song.ID
	say(t, r, "用QQ音乐播放赵雷的成都")
	if s := r.Status().Current.Song; s.Source != "qq" || s.ID != "qq:2" {
		t.Fatal(s)
	}
	lib.Prefer("qq")
	r, err = Open(lib, nil, file)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status().Current.Song.ID != "qq:2" || r.Status().Playing {
		t.Fatal("lost queue on restart")
	}
	say(t, r, "下一首")
	if s := r.Status().Current.Song; s.Source != "netease" || s.ID != next {
		t.Fatal("did not return to original queue", s)
	}
}
