package music

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"zaiting/internal/diagnostic"
	"zaiting/internal/names"
	"zaiting/internal/online"
)

// Choice travels with the queue slot. It never becomes part of the song
// metadata or the platform's listening history.
type Choice struct {
	Reason string `json:"reason,omitempty"`
	Fresh  bool   `json:"fresh,omitempty"`
}

type discoverySource interface {
	Discover(context.Context) (*online.Discovery, error)
	FullTracks(context.Context, []string) (map[string]bool, error)
}

func (a Household) Discover(ctx context.Context) (*online.Discovery, error) {
	return a.Cloud.Discover(ctx)
}
func (a Household) FullTracks(ctx context.Context, ids []string) (map[string]bool, error) {
	return a.Cloud.FullTracks(ctx, ids)
}

// Mix always generates a new order. Providers without listening history
// can still supply familiar songs via likes and discoveries via daily picks.
func Mix(ctx context.Context, lib Library, member, platform string, recent []string) (Collection, error) {
	var source discoverySource
	var provider Provider
	var stamp int64
	if services, ok := lib.(*Services); ok {
		services = services.For(member)
		if platform == "" {
			platform = services.Default()
		}
		if platform == "" {
			return Collection{}, online.ErrNotSigned
		}
		provider = services.Provider(platform)
		if provider == nil {
			return Collection{}, ErrProvider
		}
		a := provider.Account()
		if !a.Linked || a.Expired {
			return Collection{}, notConnected(provider)
		}
		stamp = a.LinkedMS
		source, _ = provider.(discoverySource)
	} else {
		source, _ = lib.(discoverySource)
	}
	diagnostic.Start(ctx, "music", "挑选熟歌和推荐", "随便听听")
	var pool *online.Discovery
	if source != nil {
		var err error
		pool, err = source.Discover(ctx)
		if err != nil {
			return Collection{}, err
		}
	} else {
		selected := Select(lib, platform)
		liked, e := selected.Browse(ctx, member, "liked", "")
		daily, err := selected.Browse(ctx, member, "daily", "")
		if e != nil && err != nil {
			return Collection{}, err
		}
		pool = &online.Discovery{Liked: liked.Songs, Daily: daily.Songs}
	}
	candidates := mixCandidates(pool, recent, time.Now())
	if len(candidates) == 0 {
		return Collection{}, online.ErrEmpty
	}
	if source != nil {
		// A single batch checks two rounds plus spares. If the batch check
		// itself is unavailable, normal per-song resolution is still mandatory.
		shortlist := weave(candidates, 40)
		ids := make([]string, len(shortlist))
		for i, it := range shortlist {
			ids[i] = it.song.ID
		}
		diagnostic.Start(ctx, "music", "检查候选整曲", "不可播的歌优先用同类候选替换")
		check, cancel := context.WithTimeout(ctx, 2200*time.Millisecond)
		full, err := source.FullTracks(check, ids)
		cancel()
		if err == nil {
			candidates = slices.DeleteFunc(shortlist, func(it candidate) bool { return !full[it.song.ID] })
			if len(candidates) == 0 {
				return Collection{}, online.ErrNoAudio
			}
		} else if errors.Is(err, online.ErrNotSigned) || errors.Is(err, online.ErrLimited) {
			return Collection{}, err
		} else {
			diagnostic.Warn(ctx, "批量检查暂不可用，改为播放前逐首确认")
		}
	}
	if err := ctx.Err(); err != nil {
		return Collection{}, err
	}
	if provider != nil {
		if a := provider.Account(); !a.Linked || a.Expired || a.LinkedMS != stamp {
			return Collection{}, notConnected(provider)
		}
	}
	size := 20
	if len(candidates) < size {
		size = 10
	}
	c := Collection{Name: "随便听听"}
	fresh := 0
	for _, it := range weave(candidates, size) {
		if it.Fresh {
			fresh++
		}
		song := it.song
		if provider != nil {
			song.Source = provider.Name()
		}
		song.LinkedMS = stamp
		c.Songs = append(c.Songs, song)
		c.Mix = append(c.Mix, it.Choice)
	}
	diagnostic.Start(ctx, "music", "排好随便听听", fmt.Sprintf("熟歌 %d 首 · 推荐 %d 首", len(c.Songs)-fresh, fresh))
	return c, nil
}

type candidate struct {
	song Song
	Choice
	artist, recording                       string
	local                                   int
	hot, old, liked, ranked, familiarArtist bool
}

func mixCandidates(p *online.Discovery, recent []string, now time.Time) []candidate {
	// Never label a missing date as an old listen. A known recording is
	// familiar even if a recommendation source also happens to contain it.
	artists := map[string]bool{}
	for _, s := range p.Top {
		for _, a := range strings.Split(s.Artist, "/") {
			if a != "" {
				artists[a] = true
			}
		}
	}
	seen := map[string]*candidate{}
	var pool []*candidate
	add := func(s Song, reason string, fresh bool) *candidate {
		if s.ID == "" || s.ID == "0" || s.Title == "" || s.Artist == "" || s.DurationMS <= 0 {
			return nil
		}
		if c := seen[s.ID]; c != nil {
			return c
		}
		played := p.Recent[s.ID]
		age := now.Sub(time.UnixMilli(played))
		if fresh && played > 0 {
			// One recent play is not enough evidence for a favorite, and this
			// song no longer counts as a discovery.
			return nil
		}
		title, _ := names.SplitTitle(s.Title)
		artist, _, _ := strings.Cut(s.Artist, "/")
		c := &candidate{song: s, Choice: Choice{Reason: reason, Fresh: fresh}, artist: names.Norm(artist),
			recording: names.Norm(title) + "|" + names.Norm(artist), hot: played > 0 && age <= 30*24*time.Hour,
			old: played > 0 && age > 90*24*time.Hour}
		for _, a := range strings.Split(s.Artist, "/") {
			if artists[a] {
				c.familiarArtist = true
				break
			}
		}
		if i := slices.Index(recent, s.ID); i >= 0 {
			c.local = len(recent) - i
		}
		seen[s.ID] = c
		pool = append(pool, c)
		return c
	}
	for _, s := range p.Top {
		if c := add(s, "常听", false); c != nil {
			c.ranked = true
		}
	}
	for _, s := range p.Liked {
		if c := add(s, "红心", false); c != nil {
			c.liked = true
		}
	}
	for _, s := range p.Week {
		if c := add(s, "本周听过", false); c != nil {
			c.hot = true
			c.old = false
		}
	}
	for _, feed := range []struct {
		songs  []Song
		reason string
	}{{p.Radar, "私人雷达"}, {p.Heart, "心动推荐"}, {p.FM, "私人漫游"}, {p.Daily, "每日推荐"}} {
		for _, s := range feed.songs {
			add(s, feed.reason, true)
		}
	}
	// Prefer the familiar copy when another edition exists. Don't play two
	// different releases of the same title and artist in one batch.
	recordings := map[string]bool{}
	var out []candidate
	for _, v := range pool {
		if recordings[v.recording] {
			continue
		}
		recordings[v.recording] = true
		if v.ranked && v.old {
			v.Reason = "久违的歌"
		}
		out = append(out, *v)
	}
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// One ten-track phrase. Prioritize the requested category, then avoid
// recently played songs and clumps of the same artist. A small account
// can borrow from the other category rather than repeating a recording.
var pattern = [...]string{"久违的歌", "红心", "私人雷达", "常听", "红心", "心动推荐", "常听", "久违的歌", "私人漫游", "红心"}

func weave(in []candidate, count int) []candidate {
	pool := slices.Clone(in)
	out := make([]candidate, 0, min(len(pool), count))
	for len(pool) > 0 && len(out) < count {
		slot := len(out) % len(pattern)
		want := pattern[slot]
		fresh := slot == 2 || slot == 5 || slot == 8
		best, high := 0, -1<<30
		for i, it := range pool {
			score := 0
			if it.Fresh == fresh {
				score += 10000
			}
			if it.local > 0 {
				score -= 2000 + it.local*10
			}
			if it.hot {
				score -= 500
			}
			for _, prior := range out[max(0, len(out)-2):] {
				if prior.artist == it.artist {
					score -= 100
				}
			}
			if it.Reason == want || want == "红心" && it.liked || want == "常听" && it.ranked {
				score += 40
			}
			if want == "私人雷达" && it.familiarArtist {
				score += 20
			}
			if want == "久违的歌" && it.ranked && !it.liked {
				score += 10
			}
			if score > high {
				best, high = i, score
			}
		}
		out = append(out, pool[best])
		pool = slices.Delete(pool, best, best+1)
	}
	return out
}
