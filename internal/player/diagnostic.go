package player

import (
	"context"
	"strconv"
	"zaiting/internal/diagnostic"
)

var labels = map[string]string{
	"mode": "播放模式", "start": "播放列表", "only": "只播一首", "play": "立即插播", "speak": "文字点歌", "enqueue": "下一首播放", "previous": "上一首", "next": "下一首",
	"pause": "暂停", "stop": "停止", "resume": "继续播放", "volume": "调节音量", "seek": "跳转进度", "finish": "设置播完停止", "jump": "跳到指定歌曲", "remove": "移出队列",
}
var listNames = map[string]string{"mix": "随便听听", "daily": "每日推荐", "liked": "我喜欢的音乐", "playlist": "我的歌单", "named": "按歌单名查找", "artist": "歌手热门歌曲"}

func (r *Room) startTrace(ctx context.Context, member, origin string, a Action) context.Context {
	label := labels[a.Kind]
	if label == "" {
		label = "其他操作"
	}
	if a.Kind == "start" && listNames[a.Source] != "" {
		label = listNames[a.Source]
	}
	if a.Kind == "seek" && a.Value >= 0 {
		label += " · " + strconv.FormatInt(a.Value/1000, 10) + " 秒"
	}
	ctx = r.log.Begin(ctx, member, origin, label)
	if a.Kind != "start" && a.Kind != "only" && a.Kind != "play" && a.Kind != "speak" && a.Kind != "enqueue" {
		song := r.Status().Current.Song
		diagnostic.Song(ctx, song.Title, song.Artist)
	}
	return ctx
}

func (r *Room) Diagnostics(member string, admin bool) []diagnostic.Run {
	return r.log.List(member, admin)
}

// Record a later loss of playback as a separate event. A successful command
// remains successful even if the speaker changes sources a few seconds later.
func (r *Room) lost(ctx context.Context, item Item, reason, message string) {
	c := r.log.Begin(ctx, item.Owner, "音箱状态", "播放中断")
	diagnostic.Song(c, item.Song.Title, item.Song.Artist)
	diagnostic.Start(c, "output", "检查播放状态", reason)
	diagnostic.End(c, message)
	r.Notice(message)
}

func (r *Room) Voice(ctx context.Context, member string, a Action, lag int64) error {
	return r.VoiceFrom(ctx, r, member, a, lag)
}

// A shared room is controlled by one speaking member. Only that speaker
// can be answering the user, not every output in the group.
func (r *Room) VoiceFrom(ctx context.Context, source *Room, member string, a Action, lag int64) error {
	return r.perform(ctx, member, a, source, lag)
}
