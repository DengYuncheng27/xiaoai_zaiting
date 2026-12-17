package music

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"zaiting/internal/diagnostic"
	"zaiting/internal/names"
)

// ErrUnclaimed means the listener did not acquire this request. It must
// not stop the native player, replace the queue or report a speaker error.
var ErrUnclaimed = errors.New("没有找到可播放的整曲")

const (
	voiceCandidates = 3
	liveCandidates  = 2
)

// Keep search results local to this request. The first pass may find a
// performance before another service identifies the studio recording.
type voiceSearch struct {
	provider  Provider
	songs     []Song
	remaining time.Duration
}

func (v *voiceSearch) Browse(ctx context.Context, member, source, query string) (Collection, error) {
	c, err := browse(ctx, v.provider, member, source, query)
	v.songs = append(v.songs, c.Songs...)
	return c, err
}

// VoiceSong treats a spoken platform as a preference for a single song.
// A non-empty ID is an already identified recording whose source failed.
// Never broaden a recording into a fresh fuzzy search or repeat that ID.
func (s *Services) VoiceSong(ctx context.Context, member, preferred string, want Song) (Song, error) {
	s = s.For(member)
	ps := s.active()
	known := want.ID != ""
	if known {
		origin, _, _ := SplitID(want.ID)
		if i := slices.IndexFunc(ps, func(p Provider) bool { return p.Name() == origin }); i >= 0 {
			last := ps[i]
			copy(ps[i:], ps[i+1:])
			ps[len(ps)-1] = last
		}
	} else if i := slices.IndexFunc(ps, func(p Provider) bool { return p.Name() == preferred }); i > 0 {
		first := ps[i]
		copy(ps[1:], ps[:i])
		ps[0] = first
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	request := want
	var searches []voiceSearch
	for i, p := range ps {
		if ctx.Err() != nil {
			break
		}
		// Leave time for the second account even if the first service is slow.
		step, stop := context.WithTimeout(ctx, 3500*time.Millisecond)
		if i > 0 || known || preferred != "" && p.Name() != preferred {
			diagnostic.Start(ctx, "music", "改查"+p.Label(), "保留歌名、歌手和版本")
		}
		search := voiceSearch{provider: p}
		song, err := s.voiceOn(step, &search, member, &want)
		deadline, _ := step.Deadline()
		search.remaining = time.Until(deadline)
		if step.Err() != nil {
			err = step.Err()
		}
		stop()
		if err == nil {
			return song, nil
		}
		diagnostic.Warn(ctx, p.Label()+" · "+safeReason(err))
		if search.remaining > 0 {
			searches = append(searches, search)
		}
	}
	// Only a new, unqualified song request may change recording. A queue
	// entry or retry after an audio failure already identifies a specific cut.
	if !known && plainTitle(request.Title) && plainTitle(want.Title) && want.Artist != "" &&
		(request.Artist == "" || sameCredits(request.Artist, want.Artist)) {
		for _, search := range searches {
			if ctx.Err() != nil {
				break
			}
			step, stop := context.WithTimeout(ctx, search.remaining)
			song, err := s.liveOn(step, search, member, want)
			if step.Err() != nil {
				err = step.Err()
			}
			stop()
			if err == nil {
				diagnostic.Song(ctx, song.Title, song.Artist)
				return song, nil
			}
			diagnostic.Warn(ctx, search.provider.Label()+" · "+safeReason(err))
		}
	}
	return Song{}, ErrUnclaimed
}

func (s *Services) voiceOn(ctx context.Context, search *voiceSearch, member string, want *Song) (Song, error) {
	p := search.provider
	var page []Song
	var first Song
	if want.ID == "" {
		var err error
		first, page, err = searchMatches(ctx, search, member, voiceTitle(want.Title), want.Artist, p.Label())
		if err != nil {
			return Song{}, err
		}
		// Once a singer and recording have been identified, all subsequent
		// candidates must match, even if the request omitted the singer.
		*want = first
		diagnostic.Song(ctx, first.Title, first.Artist)
	} else {
		title, _ := names.SplitTitle(want.Title)
		diagnostic.Start(ctx, "music", "搜索同版歌曲", p.Label())
		c, err := search.Browse(ctx, member, "search", strings.TrimSpace(title+" "+want.Artist))
		if err != nil {
			return Song{}, err
		}
		page = c.Songs
	}
	// Live recordings in particular are often indexed by programme
	// rather than singer. Try the album once only if the first page
	// did not contain this recording. Verify the full credits again.
	if first.ID == "" && !slices.ContainsFunc(page, func(s Song) bool {
		return s.ID != want.ID && SameRecording(*want, s)
	}) {
		title, _ := names.SplitTitle(want.Title)
		album := strings.TrimSpace(episodeSuffix.ReplaceAllString(want.Album, ""))
		if album != "" && names.Norm(album) != names.Norm(title) && names.Norm(album) != names.Norm(want.Artist) && ctx.Err() == nil {
			diagnostic.Start(ctx, "music", "按专辑核对版本", p.Label())
			c, err := search.Browse(ctx, member, "search", strings.TrimSpace(title+" "+album))
			if err != nil {
				return Song{}, err
			}
			page = c.Songs
		}
	}
	seen := map[string]bool{want.ID: true}
	candidates := make([]Song, 0, voiceCandidates)
	if first.ID != "" {
		candidates = append(candidates, first)
	}
	for _, song := range page {
		if len(candidates) == voiceCandidates {
			break
		}
		if seen[song.ID] || !SameRecording(*want, song) {
			continue
		}
		seen[song.ID] = true
		candidates = append(candidates, song)
	}
	return s.tryVoice(ctx, p, candidates, "确认整曲权限")
}

func (s *Services) tryVoice(ctx context.Context, p Provider, candidates []Song, label string) (Song, error) {
	err := ErrNoMatch
	for _, song := range candidates {
		if ctx.Err() != nil {
			return Song{}, ctx.Err()
		}
		diagnostic.Start(ctx, "music", label, p.Label())
		err = s.prime(ctx, p, song)
		if err == nil {
			return song, nil
		}
		diagnostic.Warn(ctx, p.Label()+" · "+safeReason(err))
	}
	return Song{}, err
}

func plainTitle(title string) bool {
	_, extra := names.SplitTitle(title)
	n := names.Norm(title)
	return n != "" && extra == "" && len(names.Versions(n)) == 0 &&
		!strings.HasSuffix(n, "版") && !strings.HasSuffix(n, "版本") && !strings.Contains(n, "录音室")
}

func (s *Services) liveOn(ctx context.Context, search voiceSearch, member string, want Song) (Song, error) {
	p := search.provider
	diagnostic.Start(ctx, "music", "尝试同歌手现场版", p.Label())
	candidates := liveMatches(search.songs, want)
	if len(candidates) == 0 {
		// Speech may drop the last syllable (e.g. 啊). Search with the
		// catalogue title, not the original, possibly truncated query.
		c, err := browse(ctx, p, member, "search", want.Title+" "+want.Artist+" Live")
		if err != nil {
			return Song{}, err
		}
		candidates = liveMatches(c.Songs, want)
	}
	return s.tryVoice(ctx, p, candidates, "确认现场版整曲权限")
}

func liveMatches(songs []Song, want Song) []Song {
	var matches []Song
	title := names.Norm(want.Title)
	seen := map[string]bool{want.ID: true, "": true}
	for _, song := range songs {
		if seen[song.ID] {
			continue
		}
		// Only a plain live suffix is allowed. Do not turn a cover,
		// medley, remix or a different line-up into a fallback.
		suffix, ok := strings.CutPrefix(names.Norm(song.Title), title)
		if !ok {
			continue
		}
		switch suffix {
		case "live", "live版", "现场", "现场版", "现场版本", "演唱会", "演唱会版":
		default:
			continue
		}
		if names.VersionPenalty(song.Album, "live 现场 演唱会") > 0 || !sameCredits(want.Artist, song.Artist) {
			continue
		}
		seen[song.ID] = true
		matches = append(matches, song)
		if len(matches) == liveCandidates {
			break
		}
	}
	return matches
}

var episodeSuffix = regexp.MustCompile(`\s*第[0-9零〇一二三四五六七八九十百两]+[期集]\s*$`)
var liveSuffix = strings.NewReplacer("现场版本", "Live", "现场版", "Live", "live版", "Live", "Live版", "Live")

func voiceTitle(s string) string {
	return liveSuffix.Replace(s)
}

// SameRecording compares releases across platforms. Require a one-to-one
// match of the full credits (including aliases), the version and length.
// Treat a missing duration conservatively when comparing two releases.
func SameRecording(a, b Song) bool {
	if title := names.Norm(voiceTitle(a.Title)); title == "" || title != names.Norm(voiceTitle(b.Title)) {
		return false
	}
	if a.DurationMS > 0 && b.DurationMS > 0 {
		if delta := a.DurationMS - b.DurationMS; delta > 3000 || delta < -3000 {
			return false
		}
	} else if a.Album == "" || names.Norm(a.Album) != names.Norm(b.Album) {
		return false
	}
	if names.VersionPenalty(voiceTitle(a.Album), voiceTitle(b.Album+" "+b.Title)) > 0 ||
		names.VersionPenalty(voiceTitle(b.Album), voiceTitle(a.Album+" "+a.Title)) > 0 {
		return false
	}
	return sameCredits(a.Artist, b.Artist)
}

func sameCredits(a, b string) bool {
	credits := slices.Collect(names.ArtistCredits(b))
	if len(credits) == 0 {
		return false
	}
	for credit := range names.ArtistCredits(a) {
		i := slices.IndexFunc(credits, func(c string) bool { return names.SameArtist(credit, c) })
		if i < 0 {
			return false
		}
		credits = slices.Delete(credits, i, i+1)
	}
	return len(credits) == 0
}
