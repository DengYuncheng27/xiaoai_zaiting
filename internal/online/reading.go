package online

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrReading = errors.New("网易云暂时没有返回内容，请稍后重试")

const CommentPage = 16

type Lyrics struct {
	Original     string `json:"original"`
	Translation  string `json:"translation,omitempty"`
	YRC          string `json:"yrc,omitempty"`
	YTranslation string `json:"ytranslation,omitempty"`
	Instrumental bool   `json:"instrumental,omitempty"`
	CanMatch     bool   `json:"canMatch,omitempty"`
	FromAlbum    string `json:"fromAlbum,omitempty"`
}

type Comment struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar,omitempty"`
	Text   string `json:"text"`
	Time   int64  `json:"time"`
	Likes  int64  `json:"likes"`
	Reply  string `json:"reply,omitempty"`
}
type Discussion struct {
	Items []Comment `json:"items"`
	Total int64     `json:"total"`
	Next  int       `json:"next,omitempty"`
}

// These are public song resources. Use neither personal sessions nor the
// music player's client cookies. Keep playback independent of this read.
func (n *Netease) readSong(ctx context.Context, path string, out any) error {
	base := n.Base
	if base == "" {
		base = "https://music.163.com"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+path, nil)
	if err != nil {
		return ErrReading
	}
	req.Header.Set("Referer", "https://music.163.com/")
	req.Header.Set("User-Agent", userAgent)
	c := *n.Client
	c.Jar = nil
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Do(req)
	// A transient connection failure should not look like missing lyrics.
	// Never retry a rate limit, a platform refusal or a redirect.
	if strings.HasPrefix(path, "/api/song/lyric?") && ctx.Err() == nil &&
		(err != nil || res.StatusCode == 502 || res.StatusCode == 503 || res.StatusCode == 504) {
		if err == nil {
			res.Body.Close()
		}
		select {
		case <-ctx.Done():
			return ErrReading
		case <-time.After(700 * time.Millisecond):
		}
		res, err = c.Do(req.Clone(ctx))
	}
	if err != nil {
		return ErrReading
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return ErrLimited
	}
	if res.StatusCode != http.StatusOK {
		return ErrReading
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return ErrReading
	}
	var header struct{ Code int }
	if json.Unmarshal(data, &header) != nil {
		return ErrReading
	}
	switch header.Code {
	case -460, -462, 405, 429:
		return ErrLimited
	case 200:
	default:
		return ErrReading
	}
	if json.Unmarshal(data, out) != nil {
		return ErrReading
	}
	return nil
}

func (n *Netease) LyricsFor(ctx context.Context, id int64) (Lyrics, error) {
	var res struct {
		Lrc                  *struct{ Lyric string }
		Tlyric, Yrc, Ytlrc   struct{ Lyric string }
		Nolyric, Uncollected bool
	}
	// These are cached versions, not feature flags. Sending lv=1 suppresses
	// the LRC body for version-one songs. On a cache miss request all bodies.
	err := n.readSong(ctx, "/api/song/lyric?lv=-1&kv=-1&tv=-1&yv=-1&ytv=-1&id="+strconv.FormatInt(id, 10), &res)
	if err != nil {
		return Lyrics{}, err
	}
	out := Lyrics{Translation: strings.TrimSpace(res.Tlyric.Lyric), Instrumental: res.Nolyric}
	if res.Lrc != nil {
		out.Original = strings.TrimSpace(res.Lrc.Lyric)
	}
	if !out.Instrumental {
		out.YRC = strings.TrimSpace(res.Yrc.Lyric)
		if out.YRC != "" {
			out.YTranslation = strings.TrimSpace(res.Ytlrc.Lyric)
		}
	}
	if out.Original == "" && out.YRC == "" && !out.Instrumental {
		if res.Lrc == nil && !res.Uncollected {
			return Lyrics{}, ErrReading
		}
		out.CanMatch = true
	}
	return out, nil
}

type rawReader struct{ Nickname, AvatarURL string }
type rawComment struct {
	CommentID, LikedCount, Time int64
	Content                     string
	User                        rawReader
	BeReplied                   []struct {
		Content string
		User    rawReader
	}
}

func avatarURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.User != nil || u.Port() != "" || !(u.Scheme == "https" || u.Scheme == "http") || !strings.HasSuffix(strings.ToLower(u.Hostname()), ".music.126.net") {
		return ""
	}
	u.Scheme = "https"
	u.RawQuery = "param=72y72"
	u.Fragment = ""
	return u.String()
}

func (n *Netease) CommentsFor(ctx context.Context, id int64, hot bool, offset int) (Discussion, error) {
	resource := "comments"
	if hot {
		resource = "hotcomments"
	}
	var res struct {
		HotComments, Comments []rawComment
		More, HasMore         bool
		Total                 int64
	}
	path := fmt.Sprintf("/api/v1/resource/%s/R_SO_4_%d?limit=%d&offset=%d", resource, id, CommentPage, offset)
	if err := n.readSong(ctx, path, &res); err != nil {
		return Discussion{}, err
	}
	list, more := res.Comments, res.More
	if hot {
		list, more = res.HotComments, res.HasMore
	}
	out := Discussion{Items: []Comment{}, Total: res.Total}
	if len(list) > CommentPage {
		list = list[:CommentPage]
	}
	if next := offset + len(list); len(list) > 0 && more && next <= 5000 {
		out.Next = next
	}
	for _, v := range list {
		text := strings.TrimSpace(v.Content)
		if text == "" || v.CommentID <= 0 {
			continue
		}
		item := Comment{ID: strconv.FormatInt(v.CommentID, 10), Name: v.User.Nickname, Avatar: avatarURL(v.User.AvatarURL), Text: text, Time: v.Time, Likes: v.LikedCount}
		if len(v.BeReplied) > 0 && strings.TrimSpace(v.BeReplied[0].Content) != "" {
			reply := v.BeReplied[0]
			item.Reply = reply.User.Nickname + "　" + strings.TrimSpace(reply.Content)
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}
