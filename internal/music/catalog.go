// Package music provides the household library to all authenticated players.
package music

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"zaiting/internal/diagnostic"
	"zaiting/internal/names"
	"zaiting/internal/online"
)

type Song = online.Saved
type List = online.NeteaseList
type Collection struct {
	Name    string   `json:"name"`
	Songs   []Song   `json:"songs,omitempty"`
	Lists   []List   `json:"lists,omitempty"`
	Omitted int      `json:"omitted,omitempty"`
	Mix     []Choice `json:"mix,omitempty"` // aligned with Songs, only for 随便听听
}
type Library interface {
	Browse(ctx context.Context, member, source, query string) (Collection, error)
}

// Household represents a single NetEase connection selected by Services.For.
type Household struct{ Cloud *online.Netease }

var ErrUnknown = errors.New("没有找到这张歌单或歌手")
var ErrNoMatch = errors.New("没找到匹配的歌曲，试试加上歌手名")

func (a Household) Browse(ctx context.Context, _ string, source, query string) (Collection, error) {
	n := a.Cloud
	if n == nil || !n.Linked() {
		return Collection{}, online.ErrNotSigned
	}
	var c Collection
	var err error
	switch source {
	case "song":
		var song Song
		song, err = n.Song(ctx, query)
		c = Collection{Name: "点歌", Songs: []Song{song}}
	case "search":
		if strings.TrimSpace(query) == "" {
			return c, ErrNoMatch
		}
		c.Name = "搜索结果"
		c.Songs, err = n.Search(ctx, query)
	case "daily":
		c.Name = "每日推荐"
		c.Songs, err = n.Daily(ctx)
	case "artist":
		var p online.ShelfPage
		p, err = n.FindArtists(ctx, query, 1, 12)
		if err != nil {
			return c, err
		}
		for _, artist := range p.Items {
			if names.ArtistMatch(artist.Name, query) {
				_, c.Songs, err = n.ArtistSongs(ctx, artist.ID)
				c.Name = artist.Name + "的歌"
				return c, err
			}
		}
		return c, ErrUnknown
	case "lists", "liked", "named":
		lists, e := n.MyPlaylists(ctx)
		if e != nil {
			return c, e
		}
		if source == "lists" {
			return Collection{Name: "我的歌单", Lists: lists}, nil
		}
		for _, l := range lists {
			if (source == "liked" && l.Liked) || (source == "named" && names.Norm(l.Name) == names.Norm(query)) {
				list, e := n.Playlist(ctx, l.ID)
				if l.Liked {
					list.Name = "我喜欢的音乐"
				}
				return Collection{Name: list.Name, Songs: list.Songs}, e
			}
		}
		return c, ErrUnknown
	case "playlist":
		var l List
		l, err = n.Playlist(ctx, query)
		c = Collection{Name: l.Name, Songs: l.Songs}
	default:
		return c, ErrUnknown
	}
	return c, err
}

// Pick prefers the requested recording. Exact title + credit always beats
// a near spelling, and the catalogue order breaks ties. Never pick a random hit.
func Pick(songs []Song, title, artist string) (Song, error) {
	return pick(songs, title, artist, nil)
}

type breakdown struct {
	credit, title, version, invalid, index int
	reason                                 string
}

func (b breakdown) describe(total int) string {
	str := strconv.Itoa(total) + " 首候选"
	if b.index > 0 {
		str += " · 命中第 " + strconv.Itoa(b.index) + " 首"
		if b.reason != "" {
			str += " · " + b.reason
		}
	}
	for _, item := range []struct {
		n     int
		label string
	}{{b.credit, "歌手不符"}, {b.title, "歌名不符"}, {b.version, "版本不符"}, {b.invalid, "资料不全"}} {
		if item.n > 0 {
			str += " · " + strconv.Itoa(item.n) + " 首" + item.label
		}
	}
	return str
}
func pick(songs []Song, title, artist string, info *breakdown) (Song, error) {
	best := 0
	var pick Song
	for i, s := range songs {
		if s.ID == "" || s.Title == "" {
			if info != nil {
				info.invalid++
			}
			continue
		}
		base, _ := names.SplitTitle(s.Title)
		whole := names.Norm(s.Title) == names.Norm(title)
		precise := artist == "" || names.ArtistMatch(s.Artist, artist)
		// A title containing 的 (e.g. 亲爱的你) can look like a credit.
		joined := artist != "" && names.Norm(artist+"的"+title) == names.Norm(s.Title)
		score := 0
		switch {
		case joined:
			score = 110
		case !precise && !names.CreditNear(s.Artist, artist):
			if info != nil {
				info.credit++
			}
			continue
		case whole:
			score = 100
		case names.Norm(base) == names.Norm(title):
			score = 85
		case precise && names.NearTitle(names.Norm(base), names.Norm(title), artist != ""):
			score = 60
		default:
			if info != nil {
				info.title++
			}
			continue
		}
		if !joined {
			if !precise {
				score -= 32
			}
			if names.VersionPenalty(s.Title, title) > 0 {
				if info != nil {
					info.version++
				}
				continue
			}
			if names.VersionPenalty(s.Album, title) > 0 {
				score -= 5
			}
		}
		if score > best {
			best = score
			pick = s
			if info != nil {
				info.index = i + 1
				switch {
				case joined:
					info.reason = "完整歌名匹配"
				case !precise:
					info.reason = "近似歌手名"
				case artist != "" && names.Norm(artist) != names.Norm(s.Artist):
					info.reason = "歌手别名匹配"
				case !whole:
					info.reason = "近似歌名"
				default:
					info.reason = "精确匹配"
				}
			}
		}
	}
	if best == 0 {
		return Song{}, ErrNoMatch
	}
	return pick, nil
}

func Lookup(ctx context.Context, lib Library, member, title, artist string) (Song, error) {
	if multi, ok := lib.(interface {
		Lookup(context.Context, string, string, string) (Song, error)
	}); ok {
		return multi.Lookup(ctx, member, title, artist)
	}
	return lookup(ctx, lib, member, title, artist, "网易云")
}

func lookup(ctx context.Context, lib Library, member, title, artist, label string) (Song, error) {
	song, _, err := searchMatches(ctx, lib, member, title, artist, label)
	return song, err
}

// Keep the matching search page around so voice playback can check other
// editions of the same recording without a second catalogue request.
func searchMatches(ctx context.Context, lib Library, member, title, artist, label string) (Song, []Song, error) {
	diagnostic.Start(ctx, "music", "搜索"+label, "")
	c, err := lib.Browse(ctx, member, "search", strings.TrimSpace(title+" "+artist))
	if err != nil {
		return Song{}, nil, err
	}
	match := func(c Collection) (Song, error, string) {
		diagnostic.Start(ctx, "music", "核对歌名和歌手", "")
		var info breakdown
		s, e := pick(c.Songs, title, artist, &info)
		details := info.describe(len(c.Songs))
		diagnostic.Note(ctx, details)
		return s, e, details
	}
	s, err, detail := match(c)
	if err != nil && artist != "" {
		// A title containing 的 can look like an artist followed by a title.
		diagnostic.Warn(ctx, detail+" · 改用完整歌名")
		diagnostic.Start(ctx, "music", "按完整歌名再查一次", "")
		alt, e := lib.Browse(ctx, member, "search", artist+"的"+title)
		if e != nil {
			return Song{}, nil, e
		}
		c = alt
		s, err, _ = match(c)
	}
	return s, c.Songs, err
}
