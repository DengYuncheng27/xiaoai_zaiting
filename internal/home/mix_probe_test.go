//go:build neteaseprobe

package home

import (
	"testing"
	"time"
	"zaiting/internal/music"
	"zaiting/internal/player"
)

// No devices, audio, preference changes, song titles or login details.
func TestNeteaseMix(t *testing.T) {
	n, owner := probeAccount(t)
	svc := music.NewServices("", music.Household{Cloud: n})
	start := time.Now()
	pool, err := n.Discover(t.Context())
	if err != nil {
		t.Fatal("unable to read discovery sources")
	}
	t.Logf("discovery ms=%d top=%d week=%d recent=%d liked=%d radar=%d heart=%d fm=%d daily=%d", time.Since(start).Milliseconds(), len(pool.Top), len(pool.Week), len(pool.Recent), len(pool.Liked), len(pool.Radar), len(pool.Heart), len(pool.FM), len(pool.Daily))
	r, e := player.Open(svc, nil, "")
	if e != nil {
		t.Fatal("open silent timeline")
	}
	act, e := player.Interpret("随便放点音乐")
	if e != nil || act.Source != "mix" {
		t.Fatal("mix command")
	}
	seen := map[string]bool{}
	for i := range 3 {
		if i > 0 {
			for r.Status().Next > 0 {
				if e := r.Do(t.Context(), owner.ID, player.Action{Kind: "next"}); e != nil {
					t.Fatal("silent next failed")
				}
			}
		}
		before := time.Now()
		if i == 0 {
			if r.Voice(t.Context(), owner.ID, act, 0) != nil {
				t.Fatal("mix command failed")
			}
		} else if e := r.Do(t.Context(), owner.ID, player.Action{Kind: "next"}); e != nil {
			t.Fatal("new batch failed")
		}
		q := r.Snapshot().Queue
		if !q.Current.Voice || q.Current.From != "随便听听" || !r.Status().Playing {
			t.Fatal("mix did not start")
		}
		repeated := 0
		fresh, distinct, heard := 0, map[string]bool{}, map[string]int{}
		var ids []string
		for _, it := range q.Base {
			s := it.Song
			if s.Source != "netease" || s.Artist == "" || s.Title == "" || s.DurationMS <= 0 || distinct[s.ID] {
				t.Fatal("invalid or duplicate metadata")
			}
			distinct[s.ID] = true
			if seen[s.ID] {
				repeated++
			}
			seen[s.ID] = true
			ids = append(ids, s.ID)
			if it.Fresh {
				fresh++
			}
			heard[it.Reason]++
		}
		took := time.Since(before)
		full, e := n.FullTracks(t.Context(), ids)
		if e != nil {
			t.Fatal("verification request failed")
		}
		count := 0
		for _, id := range ids {
			if full[id] {
				count++
			}
		}
		t.Logf("round=%d generation_ms=%d songs=%d familiar=%d new=%d full=%d familiar_open=%t old_open=%t repeated=%d sources=%v", i+1, took.Milliseconds(), len(ids), len(ids)-fresh, fresh, count, !q.Current.Fresh, q.Current.Reason == "久违的歌", repeated, heard)
		if !full[q.Current.Song.ID] {
			t.Fatal("opener has no full track")
		}
	}
}
