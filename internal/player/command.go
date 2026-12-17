package player

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"zaiting/internal/intent"
)

// Action is shared by the web remote and the voice listener. A client
// never supplies the account, audio URL, song metadata, or speaker credentials.
type Action struct {
	voice    bool   // set only by the Xiaomi listener, never accepted from the web
	heard    string // recognized music command, in memory only
	Kind     string `json:"kind"`
	Provider string `json:"provider,omitempty"`
	Source   string `json:"source,omitempty"`
	Query    string `json:"query,omitempty"`
	Artist   string `json:"artist,omitempty"`
	Value    int64  `json:"value,omitempty"`
	LinkedMS int64  `json:"linked_ms,omitempty"` // reject a stale list after its owner re-links
	Revision uint64 `json:"revision,omitempty"`
	Picked   bool   `json:"picked,omitempty"`
}

// InterpretVoice is used only for fresh Xiaomi records. Keep the actual
// wording (including fillers removed by Parse) out of the web action API.
func InterpretVoice(phrase string) (Action, error) {
	a, err := Interpret(phrase)
	if err != nil {
		return Action{}, err
	}
	a.heard = voiceText(phrase)
	return a, nil
}

const hiddenVoice = "音乐指令（内容已隐藏）"

func voiceText(phrase string) string {
	text := strings.Join(strings.Fields(phrase), " ")
	lower := strings.ToLower(text)
	for _, sensitive := range []string{"://", "www.", "密码", "验证码", "密钥", "token=", "cookie="} {
		if strings.Contains(lower, sensitive) {
			return hiddenVoice
		}
	}
	if r := []rune(text); len(r) > 120 {
		text = string(r[:120]) + "…"
	}
	return text
}

var (
	ErrUnrecognized = errors.New("没听出点歌指令，试试「播放邓紫棋的泡沫」")
	ErrNoSong       = errors.New("还没有播放记录，先点首歌吧")
	ErrEnd          = errors.New("已经是最后一首")
	ErrPrevious     = errors.New("已经是第一首")
	ErrBusy         = errors.New("音箱正在处理上一个请求，请稍后再试")
	ErrVoiceStopped = errors.New("已收到新的暂停或停止指令")
	ErrChanged      = errors.New("队列已经变化，请重新选择")
	ErrInvalid      = errors.New("无效的操作")
)

// Bind the platform only in the command prefix. A title or artist can
// contain a platform name, so never remove arbitrary words from the query.
var platformPrefix = regexp.MustCompile(`(?i)^(下一首|接下来|下首|只)?\s*(播放|放|听|我想听|我要听|来一首|点一首|插播)?\s*(?:用|通过|在|从)?\s*(Q\s*Q\s*音乐|扣扣音乐|网易云音乐|网易云)\s*(?:上面|里面|上|里)?的?\s*(.+)$`)

func Interpret(phrase string) (Action, error) {
	q := strings.TrimSpace(strings.TrimFunc(phrase, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) }))
	q = strings.TrimSpace(strings.TrimLeft(strings.TrimPrefix(q, "小爱同学"), " ，,。"))
	var provider string
	if m := platformPrefix.FindStringSubmatch(q); m != nil {
		provider = "qq"
		if strings.HasPrefix(m[3], "网易云") {
			provider = "netease"
		}
		q = m[1] + m[2] + m[4]
	}
	a, err := interpret(q)
	if err == nil && a.Source != "" {
		a.Provider = provider
	}
	return a, err
}
func interpret(q string) (Action, error) {
	tight := strings.Join(strings.Fields(q), "")
	switch tight {
	case "单曲循环", "开启单曲循环", "打开单曲循环", "循环播放这首歌", "循环播放这首", "重复播放这首歌":
		return Action{Kind: "mode", Query: One}, nil
	case "列表循环", "打开列表循环", "开启列表循环", "循环播放歌单", "歌单循环":
		return Action{Kind: "mode", Query: Loop}, nil
	case "顺序播放", "恢复顺序播放", "关闭单曲循环", "取消单曲循环", "取消循环", "关闭列表循环", "关闭随机播放", "取消随机播放":
		return Action{Kind: "mode", Query: Order}, nil
	case "随机播放", "打开随机播放", "开启随机播放", "打乱播放", "随机播放列表":
		return Action{Kind: "mode", Query: Shuffle}, nil
	case "播放每日推荐", "放每日推荐", "每日推荐", "播放网易云每日推荐", "播放今天的推荐", "听每日推荐", "播放日推", "听日推", "日推":
		return Action{Kind: "start", Source: "daily"}, nil
	case "随便听听", "随便听", "随便播", "随便播播", "播放随便听听", "随便来点歌", "随便播点歌", "放点歌听听", "随便放点歌", "随便放首歌", "随便放点歌听听", "随便放点音乐听听", "来点音乐", "来点歌", "放点歌", "听点音乐", "来点儿音乐", "随便播点音乐", "随便来点音乐", "随便放点儿音乐", "随便放点音乐", "放点音乐", "随机放点歌", "来首歌", "放首歌", "放音乐", "播放音乐":
		return Action{Kind: "start", Source: "mix"}, nil
	case "我喜欢的音乐", "我喜欢的歌", "播放我喜欢", "播放我的喜欢", "播放我喜欢的歌", "播放我喜欢的音乐", "播放我的红心歌单", "放我的红心歌单", "播放红心歌单", "播放网易云我喜欢的音乐":
		return Action{Kind: "start", Source: "liked"}, nil
	case "只播放这一首", "只放这一首", "就听这一首", "只听这一首", "播完这首就停", "播完这首停止", "听完这首就停", "放完这首就停":
		return Action{Kind: "finish", Value: 1}, nil
	case "继续连播", "取消播完停止":
		return Action{Kind: "finish"}, nil
	case "换首", "切一首", "换一曲":
		return Action{Kind: "next"}, nil
	}
	mode := "play"
	for _, prefix := range []string{"下一首歌播放", "下一首歌放", "下一首播放", "下一首放", "下一首听", "接下来播放", "下首放", "下一首来", "只播放", "只放", "只听", "插播"} {
		if tail, ok := strings.CutPrefix(q, prefix); ok && strings.TrimSpace(tail) != "" {
			mode = "enqueue"
			if strings.HasPrefix(prefix, "只") {
				mode = "only"
			}
			if prefix == "插播" {
				mode = "play"
			}
			q = "播放" + strings.TrimSpace(tail)
			break
		}
	}
	in := intent.Parse(q)
	switch in.Kind {
	case intent.KindSong:
		if in.Title != "" {
			return Action{Kind: mode, Source: "request", Query: in.Title, Artist: in.Artist}, nil
		}
	case intent.KindControl:
		return Action{Kind: in.Control}, nil
	case intent.KindRandom:
		if mode == "play" {
			return Action{Kind: "start", Source: "mix"}, nil
		}
	case intent.KindArtist:
		return Action{Kind: "start", Source: "artist", Query: in.Artist}, nil
	case intent.KindList:
		switch in.Control {
		case intent.ListFavorites, intent.ListNeteaseLiked:
			return Action{Kind: "start", Source: "liked"}, nil
		case intent.ListPlaylist, intent.ListNetease:
			if in.Title != "" {
				return Action{Kind: "start", Source: "named", Query: in.Title}, nil
			}
		}
	}
	return Action{}, ErrUnrecognized
}
