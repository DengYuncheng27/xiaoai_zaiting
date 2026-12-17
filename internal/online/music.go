// Package online uses NetEase's own account and full-track permissions.
// Never put a signed URL or a cookie in Saved.
package online

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
)

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

type Saved struct {
	LinkedMS   int64  `json:"-"` // in-memory account revision for a resolved track
	ID         string `json:"id"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Album      string `json:"album,omitempty"`
	Cover      string `json:"cover,omitempty"`
	DurationMS int64  `json:"duration"`
	Source     string `json:"provider,omitempty"`
	Restricted bool   `json:"-"`
	Member     bool   `json:"-"`
}
type Candidate = Saved
type text string

func (t *text) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, (*string)(t))
	}
	*t = text(b)
	return nil
}
func unesc(t text) string {
	return strings.TrimSpace(strings.ReplaceAll(html.UnescapeString(html.UnescapeString(string(t))), "\u00a0", " "))
}

func CoverID(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.HasSuffix(strings.ToLower(u.Hostname()), ".music.126.net") || u.Port() != "" || u.User != nil {
		return ""
	}
	u.Scheme = "https"
	return u.String()
}

var (
	ErrLimited    = errors.New("网易云请求频繁，请稍后再试")
	ErrNoAudio    = errors.New("没有可用的完整音频")
	ErrRestricted = errors.New("当前网易云账号没有这首歌的播放权限")
	ErrTrial      = errors.New("这首歌只有试听版")
	ErrEmpty      = errors.New("没有找到可播放的歌曲")
)

type httpError int

func (e httpError) Error() string { return fmt.Sprintf("网易云暂时不可用（%d）", e) }

func (n *Netease) Daily(ctx context.Context) ([]Saved, error) {
	cookie := n.cookie()
	if cookie == "" {
		return nil, ErrNotSigned
	}
	var r struct {
		Code int `json:"code"`
		Data struct {
			Songs []neteaseSong `json:"dailySongs"`
		} `json:"data"`
	}
	_, err := n.post(ctx, "/api/v3/discovery/recommend/songs", url.Values{"limit": {"30"}, "offset": {"0"}, "total": {"true"}}, cookie, &r)
	if err != nil {
		return nil, err
	}
	if r.Code == 301 || r.Code == 401 {
		return nil, ErrNotSigned
	}
	if r.Code != 200 {
		return nil, httpError(r.Code)
	}
	var songs []Saved
	for _, s := range r.Data.Songs {
		if s.ID > 0 && s.N != "" {
			songs = append(songs, s.saved())
		}
	}
	if len(songs) == 0 {
		return nil, ErrEmpty
	}
	return songs, nil
}
func (n *Netease) Song(ctx context.Context, id string) (Saved, error) {
	v, err := strconv.ParseInt(id, 10, 64)
	if err != nil || v <= 0 {
		return Saved{}, ErrEmpty
	}
	songs, err := n.songs(ctx, []int64{v})
	if err != nil {
		return Saved{}, err
	}
	for _, s := range songs {
		if s.ID == id {
			return s, nil
		}
	}
	return Saved{}, ErrEmpty
}
