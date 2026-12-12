package music

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"
	"zaiting/internal/online"
)

type mixSource struct {
	Demo
	pool     online.Discovery
	blocked  map[string]bool
	stamp    int64
	switched bool
	failure  error
	checks   int
}

func (s *mixSource) Name() string            { return NetEase }
func (s *mixSource) Label() string           { return "网易云" }
func (s *mixSource) Account() online.Account { return online.Account{Linked: true, LinkedMS: s.stamp} }
func (s *mixSource) Resolve(context.Context, Song) (string, error) {
	panic("a plan must not open music")
}
func (s *mixSource) Discover(context.Context) (*online.Discovery, error) { return &s.pool, nil }
func (s *mixSource) FullTracks(_ context.Context, ids []string) (map[string]bool, error) {
	s.checks++
	if len(ids) > 40 {
		panic("checked the entire library")
	}
	if s.switched {
		s.stamp++
	}
	full := map[string]bool{}
	for _, id := range ids {
		full[id] = !s.blocked[id]
	}
	return full, s.failure
}

func fixtures(first, count int) []Song {
	var songs []Song
	for i := first; i < first+count; i++ {
		id := strconv.Itoa(i)
		songs = append(songs, Song{ID: id, Source: NetEase, Title: "track " + id, Artist: "singer " + id, DurationMS: 245000})
	}
	return songs
}
func mixFixture() *mixSource {
	p := online.Discovery{Top: fixtures(1, 40), Liked: fixtures(25, 40), Week: fixtures(5, 5), Radar: fixtures(101, 20), Heart: fixtures(110, 20), FM: fixtures(140, 3), Daily: fixtures(121, 24)}
	p.Recent = map[string]int64{"1": time.Now().Add(-120 * 24 * time.Hour).UnixMilli(), "2": time.Now().Add(-110 * 24 * time.Hour).UnixMilli(), "3": time.Now().Add(-100 * 24 * time.Hour).UnixMilli(), "4": time.Now().UnixMilli(), "5": time.Now().Add(-100 * 24 * time.Hour).UnixMilli(), "101": time.Now().UnixMilli()}
	p.Radar[1].Artist = p.Top[19].Artist
	return &mixSource{pool: p, blocked: map[string]bool{"1": true, "111": true}, stamp: 123}
}

func TestMixPatternAndPermissionRefill(t *testing.T) {
	s := mixFixture()
	svc := NewServices("", s)
	for range 20 {
		c, e := Mix(t.Context(), svc, "member", "", []string{"2", "26"})
		if e != nil || len(c.Songs) != 20 || len(c.Mix) != 20 || c.Name != "随便听听" {
			t.Fatal("incomplete batch", e)
		}
		if c.Songs[0].ID != "3" || c.Mix[0].Reason != "久违的歌" {
			t.Fatal("did not promote dated favorite", c.Songs[0])
		}
		if c.Songs[2].ID != "102" {
			t.Fatal("familiar artist not preferred", c.Songs[2])
		}
		seen := map[string]bool{}
		for i, song := range c.Songs {
			if c.Mix[i].Fresh != slices.Contains([]int{2, 5, 8}, i%10) {
				t.Fatal("wrong mix", i, c.Mix)
			}
			if seen[song.ID] || s.blocked[song.ID] || slices.Contains([]string{"2", "4", "5", "6", "7", "8", "9", "26", "101"}, song.ID) {
				t.Fatal("repeat, blocked, weekly or recent", song)
			}
			seen[song.ID] = true
		}
	}
	if s.checks != 20 {
		t.Fatal("expected one batch permission request per plan", s.checks)
	}
}
func TestMixFallbackLimitsAndAccount(t *testing.T) {
	s := mixFixture()
	s.pool = online.Discovery{Daily: fixtures(6, 3)}
	svc := NewServices("", s)
	c, e := Mix(t.Context(), svc, "m", "", nil)
	if e != nil || len(c.Songs) != 3 || !c.Mix[0].Fresh {
		t.Fatal("new user", c, e)
	}
	s.pool = online.Discovery{Top: fixtures(1, 1)}
	if _, e = Mix(t.Context(), svc, "m", "", nil); !errors.Is(e, online.ErrNoAudio) {
		t.Fatal(e)
	}
	s.pool = online.Discovery{Liked: fixtures(4, 3), Radar: fixtures(4, 3)}
	s.pool.Radar = append(s.pool.Radar, Song{ID: "55", Artist: "singer 4", Title: "track 4 (Live)", DurationMS: 125000})
	c, e = Mix(t.Context(), svc, "m", "", nil)
	if e != nil || len(c.Songs) != 3 || c.Mix[0].Fresh {
		t.Fatal("overlapping sources", c, e)
	}
	s.failure = online.ErrLimited
	if _, e = Mix(t.Context(), svc, "m", "", nil); !errors.Is(e, online.ErrLimited) {
		t.Fatal(e)
	}
	s.failure = nil
	s.switched = true
	if _, e = Mix(t.Context(), svc, "m", "", nil); !errors.Is(e, online.ErrNotSigned) {
		t.Fatal("stale login", e)
	}
	if _, e = Mix(t.Context(), svc, "m", "missing", nil); !errors.Is(e, ErrProvider) {
		t.Fatal(e)
	}
}
func TestMixOrderIndependentOfCache(t *testing.T) {
	src := mixFixture()
	svc := NewServices("", src)
	var recent []string
	for range 2 {
		c, e := Mix(t.Context(), svc, "m", "", recent)
		if e != nil {
			t.Fatal(e)
		}
		for _, s := range c.Songs {
			if slices.Contains(recent, s.ID) {
				t.Fatal("replayed", s.ID)
			}
			recent = append(recent, s.ID)
		}
	}
	if src.pool.Top[0].ID != "1" || len(src.pool.Top) != 40 {
		t.Fatal("changed source material")
	}
}
