package online

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"zaiting/internal/names"
)

// Only try another release on request and only for a verified missing lyric.
// Nothing in this path may replace the playing track, its comments or its URL.
func (n *Netease) AlternateLyrics(ctx context.Context, id int64) (Lyrics, error) {
	client := *n.Client
	client.Jar = nil
	guest := &Netease{Base: n.Base, Client: &client}
	song, err := guest.Song(ctx, strconv.FormatInt(id, 10))
	if errors.Is(err, ErrEmpty) || err == nil && !studio(song) {
		return Lyrics{}, nil
	}
	if err != nil {
		return Lyrics{}, err
	}
	candidates, err := guest.Search(ctx, song.Title+" "+song.Artist)
	if err != nil {
		return Lyrics{}, err
	}
	// Try only the closest match. Even the same name, voice and duration
	// cannot prove an identical recording, so label it in the reader.
	var other Saved
	best := int64(1501)
	for _, c := range candidates {
		delta := max(song.DurationMS, c.DurationMS) - min(song.DurationMS, c.DurationMS)
		if c.ID == song.ID || delta >= best || !studio(c) || names.Norm(c.Title) != names.Norm(song.Title) || !sameCredits(song.Artist, c.Artist) {
			continue
		}
		best, other = delta, c
	}
	candidate, err := strconv.ParseInt(other.ID, 10, 64)
	if err != nil || candidate <= 0 {
		return Lyrics{}, nil
	}
	words, err := guest.LyricsFor(ctx, candidate)
	if err != nil {
		return Lyrics{}, err
	}
	if (words.Original == "" && words.YRC == "") || words.Instrumental {
		return Lyrics{}, nil
	}
	words.FromAlbum = other.Album
	if words.FromAlbum == "" {
		words.FromAlbum = "其他发行版本"
	}
	return words, nil
}

func studio(s Saved) bool {
	return s.DurationMS > 0 && names.Norm(s.Title) != "" && names.Norm(s.Artist) != "" &&
		len(names.Versions(s.Title+" "+s.Album)) == 0
}

// Require every credited performer, allowing aliases in either direction.
// A solo song is not a duet even if the first credited artist is identical.
func sameCredits(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	left, right := slices.Collect(names.ArtistCredits(a)), slices.Collect(names.ArtistCredits(b))
	if len(left) == 0 || len(left) != len(right) {
		return false
	}
	for _, singer := range left {
		i := slices.IndexFunc(right, func(c string) bool {
			return names.ArtistMatch(c, singer) || names.ArtistMatch(singer, c)
		})
		if i < 0 {
			return false
		}
		right = slices.Delete(right, i, i+1)
	}
	return true
}
