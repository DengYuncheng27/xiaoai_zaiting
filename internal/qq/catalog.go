package qq

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"zaiting/internal/music"
	"zaiting/internal/names"
	"zaiting/internal/online"
)

var mid = regexp.MustCompile(`^[a-zA-Z0-9]{14}$`)
var listID = regexp.MustCompile(`^[0-9]{1,20}$`)
var errList = errors.New("QQ 音乐里找不到这张歌单，可能已失效")

const pageSize = 100
const maxSongs = 2000

// Song MID is the stable key for search, metadata, lyrics and playback.
// Comments and library edits need the numeric ID. media_mid is only for files.
type track struct {
	ID               json.Number
	Mid, Title, Name string
	Interval         int64
	Singer           []struct{ Name, Title string }
	Album            struct{ Mid, Title, Name string }
	Pay              struct {
		Play int `json:"pay_play"`
	}
	// The public playlist endpoint can return legacy spellings.
	SongMid, SongName, AlbumMid, AlbumName string
}

func pick(words ...string) string {
	for _, w := range words {
		if v := strings.TrimSpace(html.UnescapeString(w)); v != "" {
			return v
		}
	}
	return ""
}
func (s track) song() music.Song {
	var artists []string
	for _, a := range s.Singer {
		if n := pick(a.Name, a.Title); n != "" {
			artists = append(artists, n)
		}
	}
	cover := ""
	if m := pick(s.Album.Mid, s.AlbumMid); mid.MatchString(m) {
		cover = "https://y.gtimg.cn/music/photo_new/T002R500x500M000" + m + ".jpg"
	}
	return music.Song{ID: pick(s.Mid, s.SongMid), Title: pick(s.Title, s.Name, s.SongName), Artist: strings.Join(artists, "/"), Album: pick(s.Album.Name, s.Album.Title, s.AlbumName), DurationMS: s.Interval * 1000, Cover: cover, Member: s.Pay.Play == 1}
}
func convert(rows []track) []music.Song {
	out := make([]music.Song, 0, len(rows))
	for _, row := range rows {
		s := row.song()
		if mid.MatchString(s.ID) && s.Title != "" {
			out = append(out, s)
		}
	}
	return out
}
func (c *Client) detail(ctx context.Context, id string) (track, error) {
	if !mid.MatchString(id) {
		return track{}, music.ErrID
	}
	var body struct {
		Response struct {
			SongInfo struct {
				Data struct {
					Track track `json:"track_info"`
				}
			}
		}
	}
	if err := c.get(ctx, "/getSongInfo", url.Values{"songmid": {id}}, "", &body); err != nil {
		return track{}, err
	}
	t := body.Response.SongInfo.Data.Track
	if t.Mid != id || t.song().Title == "" {
		return track{}, music.ErrNoMatch
	}
	return t, nil
}

func (c *Client) Browse(ctx context.Context, _ string, source, q string) (music.Collection, error) {
	var out music.Collection
	if c.token() == "" {
		return out, ErrLogin
	}
	switch source {
	case "song":
		s, err := c.detail(ctx, q)
		if err != nil {
			return out, err
		}
		out.Name = "点歌"
		out.Songs = []music.Song{s.song()}
	case "search":
		if strings.TrimSpace(q) == "" {
			return out, music.ErrNoMatch
		}
		var result struct{ Items []track }
		if err := c.private(ctx, "/search", url.Values{"type": {"song"}, "keyword": {q}, "limit": {"30"}}, &result); err != nil {
			return out, err
		}
		out.Name = "搜索结果"
		out.Songs = convert(result.Items)
	case "artist":
		var result struct {
			Items []struct{ SingerMID, SingerName string }
		}
		if err := c.private(ctx, "/search", url.Values{"type": {"singer"}, "keyword": {q}, "limit": {"10"}}, &result); err != nil {
			return out, err
		}
		for _, a := range result.Items {
			if !names.ArtistMatch(a.SingerName, q) || !mid.MatchString(a.SingerMID) {
				continue
			}
			var body struct{ Songs []track }
			if err := c.get(ctx, "/singer/songs", url.Values{"mid": {a.SingerMID}, "limit": {"100"}}, "", &body); err != nil {
				return out, err
			}
			out.Name = a.SingerName + "的歌"
			out.Songs = convert(body.Songs)
			return out, nil
		}
		return out, music.ErrUnknown
	case "daily":
		var body struct{ Songs []track }
		if err := c.private(ctx, "/user/daily-songs", nil, &body); err != nil {
			return out, err
		}
		out.Name = "每日推荐"
		out.Songs = convert(body.Songs)
		out.Omitted = len(body.Songs) - len(out.Songs)
	case "liked", "playlist", "lists", "named":
		if source == "liked" || source == "playlist" && q == "liked" {
			out.Name = "我喜欢的音乐"
			var err error
			out.Songs, out.Omitted, err = c.userSongs(ctx, "liked")
			return out, err
		}
		lists, err := c.lists(ctx)
		if err != nil {
			return out, err
		}
		if source == "lists" {
			out.Name = "我的歌单"
			out.Lists = lists
			return out, nil
		}
		for _, l := range lists {
			if (source == "named" && names.Norm(l.Name) == names.Norm(q)) || (source == "playlist" && l.ID == q) {
				out.Name = l.Name
				if l.Mine || l.Liked {
					out.Songs, out.Omitted, err = c.userSongs(ctx, l.ID)
				} else {
					out.Songs, out.Omitted, err = c.collected(ctx, l.ID)
				}
				return out, err
			}
		}
		return out, errList
	default:
		return out, music.ErrUnknown
	}
	return out, nil
}

// Only current-user lists can be opened. Favorites have a different QQ
// endpoint to lists the user owns. Keep IDs as text to avoid rounding.
type playlist struct {
	Tid, DissID, ID                  json.Number
	DirID                            int
	DirType                          int
	DirName, DissName, Title, Name   string
	SongCnt, SongNum, SongCount      int
	Logo, CoverURL, PicURL, DissLogo string
}

func imageURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Port() != "" || (u.Scheme != "http" && u.Scheme != "https") || !(u.Hostname() == "y.gtimg.cn" || u.Hostname() == "p.qpic.cn" || u.Hostname() == "qpic.y.qq.com") {
		return ""
	}
	u.Scheme = "https"
	return u.String()
}
func (c *Client) lists(ctx context.Context) ([]music.List, error) {
	var out []music.List
	seen := map[string]bool{}
	offset := 0
	for page := 0; page < 10; page++ {
		params := url.Values{}
		if offset > 0 {
			params.Set("favoriteOffset", strconv.Itoa(offset))
		}
		var data struct {
			Playlist           []playlist
			NextFavoriteOffset int
		}
		if err := c.private(ctx, "/user/playlist", params, &data); err != nil {
			return nil, err
		}
		for _, pl := range data.Playlist {
			id := pick(pl.Tid.String(), pl.DissID.String(), pl.ID.String())
			name := pick(pl.DirName, pl.DissName, pl.Title, pl.Name)
			liked := pl.DirID == 201 || name == "我喜欢" || name == "我喜欢的音乐"
			if liked {
				id = "liked"
				name = "我喜欢的音乐"
			} else if !listID.MatchString(id) || id == "0" || name == "" {
				continue
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			own := liked || pl.DirID > 0 && pl.DirID < 200 && pl.DirType != 2
			editable := own && !liked && pl.DirType == 0 && writableTID.MatchString(pl.Tid.String())
			out = append(out, music.List{ID: id, Name: name, Cover: imageURL(pick(pl.Logo, pl.CoverURL, pl.PicURL, pl.DissLogo)), Mine: own, Liked: liked, Editable: editable, Count: max(pl.SongCnt, pl.SongNum, pl.SongCount)})
		}
		if data.NextFavoriteOffset <= offset {
			break
		}
		offset = data.NextFavoriteOffset
	}
	return out, nil
}

func (c *Client) userSongs(ctx context.Context, id string) ([]music.Song, int, error) {
	path := "/user/liked-songs"
	params := url.Values{"limit": {strconv.Itoa(pageSize)}}
	if id != "liked" {
		if !listID.MatchString(id) {
			return nil, 0, music.ErrID
		}
		path = "/user/playlist-detail"
		params.Set("tid", id)
	}
	var out []music.Song
	var first string
	omitted := 0
	for offset := 0; offset < maxSongs; {
		params.Set("offset", strconv.Itoa(offset))
		var body struct {
			Songs []track
			More  bool
		}
		if err := c.private(ctx, path, params, &body); err != nil {
			return nil, 0, err
		}
		if len(body.Songs) == 0 {
			break
		}
		if offset > 0 && first != "" && body.Songs[0].Mid == first {
			break
		}
		first = body.Songs[0].Mid
		batch := body.Songs[:min(len(body.Songs), maxSongs-offset)]
		tracks := convert(batch)
		omitted += len(batch) - len(tracks)
		out = append(out, tracks...)
		offset += len(body.Songs)
		if !body.More {
			break
		}
	}
	return out, omitted, nil
}
func (c *Client) collected(ctx context.Context, id string) ([]music.Song, int, error) {
	if !listID.MatchString(id) {
		return nil, 0, music.ErrID
	}
	var body struct {
		Response struct{ CDList []struct{ SongList []track } }
	}
	if err := c.private(ctx, "/getSongListDetail", url.Values{"disstid": {id}}, &body); err != nil {
		return nil, 0, err
	}
	if len(body.Response.CDList) == 0 {
		return nil, 0, errList
	}
	rows := body.Response.CDList[0].SongList
	rows = rows[:min(len(rows), maxSongs)]
	songs := convert(rows)
	return songs, len(rows) - len(songs), nil
}

func (c *Client) Resolve(ctx context.Context, song music.Song) (string, error) {
	if !mid.MatchString(song.ID) {
		return "", music.ErrID
	}
	var trial, possibleMembership bool
	for _, quality := range []string{"320", "128"} {
		var body struct {
			Data struct {
				PlayURL map[string]struct {
					URL     string
					Error   json.RawMessage
					Preview bool
					Source  struct {
						Kind, Codec string
						Trial       *struct{ DurationMS int64 }
					}
					Restriction struct{ Hint struct{ Key string } }
				}
			}
		}
		if err := c.private(ctx, "/getMusicPlay/"+song.ID, url.Values{"quality": {quality}}, &body); err != nil {
			return "", err
		}
		p, ok := body.Data.PlayURL[song.ID]
		if !ok {
			continue
		}
		if p.Restriction.Hint.Key == "playback.maybe-membership" {
			possibleMembership = true
		}
		if p.Preview || p.Source.Kind == "preview" || p.Source.Trial != nil {
			trial = true
			continue
		}
		if (len(p.Error) > 0 && string(p.Error) != "false" && string(p.Error) != "null") || p.Source.Kind != "full" || p.Source.Codec != "" && p.Source.Codec != "mp3" || p.URL == "" {
			continue
		}
		u, err := url.Parse(p.URL)
		if err != nil || u.User != nil || u.Port() != "" || (u.Scheme != "http" && u.Scheme != "https") || online.AudioOrigin(u.Hostname()) != "https://y.qq.com/" {
			return "", online.ErrNoAudio
		}
		u.Scheme = "https"
		return u.String(), nil
	}
	if trial {
		return "", online.ErrTrial
	}
	return "", &music.NoFullTrack{Platform: c.Label(), MayNeedMembership: possibleMembership}
}
