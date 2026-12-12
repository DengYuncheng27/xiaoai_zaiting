package qq

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"zaiting/internal/music"
	"zaiting/internal/online"
)

// Public metadata never includes the household session. The paginated
// comment API uses opaque cursors which stay inside this adapter.
type cursorKey struct {
	mid    string
	offset int
}
type commentPage struct {
	CommentTotal int64
	CommentList  []struct {
		CommentID, RootCommentID, RootCommentContent, Nick, RootCommentNick, AvatarURL string
		PraiseNum, Time                                                                int64
	}
}

func (c *Client) Lyrics(ctx context.Context, id string) (online.Lyrics, error) {
	if !mid.MatchString(id) {
		return online.Lyrics{}, music.ErrID
	}
	var body struct {
		Response struct {
			Lyric, Trans  string
			Code, Retcode int
		}
	}
	if err := c.get(ctx, "/getLyric", url.Values{"songmid": {id}, "trans": {"1"}}, "", &body); err != nil {
		return online.Lyrics{}, err
	}
	if body.Response.Code != 0 || body.Response.Retcode != 0 {
		return online.Lyrics{}, ErrRequest
	}
	out := online.Lyrics{Original: pick(body.Response.Lyric), Translation: pick(body.Response.Trans)}
	if strings.Contains(out.Original, "此歌曲为没有填词的纯音乐") || strings.Contains(out.Original, "纯音乐，请欣赏") {
		out = online.Lyrics{Instrumental: true}
	}
	return out, nil
}
func (c *Client) Comments(ctx context.Context, id string, hot bool, offset int) (online.Discussion, error) {
	out := online.Discussion{Items: []online.Comment{}}
	if !mid.MatchString(id) || offset < 0 || offset > 5000 || (hot && offset != 0) {
		return out, music.ErrID
	}
	params := url.Values{"limit": {strconv.Itoa(online.CommentPage)}}
	if offset > 0 {
		c.mu.Lock()
		cursor := c.cursors[cursorKey{id, offset}]
		c.mu.Unlock()
		if cursor == "" {
			return out, ErrRequest
		}
		params.Set("page", strconv.Itoa((offset+online.CommentPage-1)/online.CommentPage))
		params.Set("cursor", cursor)
	}
	info, err := c.detail(ctx, id)
	if err != nil {
		return out, err
	}
	if !listID.MatchString(info.ID.String()) {
		return out, ErrRequest
	}
	params.Set("id", info.ID.String())
	var body struct {
		Code       int
		NextCursor string
		Data       struct {
			Comment commentPage
			Hot     commentPage `json:"hot_comment"`
		}
	}
	if err = c.get(ctx, "/comment/list", params, "", &body); err != nil {
		return out, err
	}
	if body.Code != 0 && body.Code != 200 {
		return out, ErrRequest
	}
	page := body.Data.Comment
	if hot {
		page = body.Data.Hot
	}
	out.Total = page.CommentTotal
	for _, r := range page.CommentList {
		text := pick(r.RootCommentContent)
		if text == "" {
			continue
		}
		out.Items = append(out.Items, online.Comment{ID: pick(r.CommentID, r.RootCommentID), Name: pick(r.RootCommentNick, r.Nick), Avatar: imageURL(r.AvatarURL), Text: text, Time: r.Time * 1000, Likes: r.PraiseNum})
	}
	next := offset + len(page.CommentList)
	if !hot && next > offset && next <= 5000 && int64(next) < out.Total && body.NextCursor != "" && len(body.NextCursor) <= 2048 && body.NextCursor != params.Get("cursor") {
		c.mu.Lock()
		if c.cursors == nil {
			c.cursors = map[cursorKey]string{}
		}
		if len(c.cursors) >= 64 {
			for k := range c.cursors {
				delete(c.cursors, k)
				break
			}
		}
		c.cursors[cursorKey{id, next}] = body.NextCursor
		c.mu.Unlock()
		out.Next = next
	}
	return out, nil
}
