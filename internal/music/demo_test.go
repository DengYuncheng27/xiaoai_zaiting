package music

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestDemoLikes(t *testing.T) {
	ctx := t.Context()
	d := NewDemoLibrary()
	liked, err := d.Browse(ctx, "", "liked", "")
	if err != nil || len(liked.Songs) == 0 {
		t.Fatal("missing sample likes", err)
	}
	for _, song := range liked.Songs {
		if ok, err := d.SongLiked(ctx, song.ID); !ok || err != nil {
			t.Fatal(song.ID, ok, err)
		}
		if err := d.SetSongLiked(ctx, song.ID, false); err != nil {
			t.Fatal(err)
		}
	}
	lists, err := d.Browse(ctx, "", "lists", "")
	if err != nil || len(lists.Lists) == 0 || !lists.Lists[0].Liked || lists.Lists[0].Count != 0 {
		t.Fatal("empty likes", lists, err)
	}
	for range 2 {
		if err := d.SetSongLiked(ctx, "20", true); err != nil {
			t.Fatal(err)
		}
	}
	for _, src := range [][2]string{{"liked", ""}, {"named", liked.Name}, {"playlist", "liked"}} {
		c, err := d.Browse(ctx, "other", src[0], src[1])
		if err != nil || len(c.Songs) != 1 || c.Songs[0].ID != "20" {
			t.Fatal(src, c, err)
		}
	}
	for _, lib := range []Library{Demo{}, NewDemoLibrary()} {
		other, err := lib.Browse(ctx, "", "liked", "")
		if err != nil || len(other.Songs) != len(liked.Songs) {
			t.Fatal("edits escaped demo instance", other, err)
		}
	}
}

func TestDemoPlaylist(t *testing.T) {
	ctx := t.Context()
	d := NewDemoLibrary()
	before, err := d.Browse(ctx, "", "playlist", "100")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := d.SongInPlaylist(ctx, "20", "100"); ok || err != nil {
		t.Fatal(ok, err)
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if err := d.AddToPlaylist(ctx, "20", "100"); err != nil {
				t.Error(err)
			}
			if ok, err := d.SongInPlaylist(ctx, "20", "100"); !ok || err != nil {
				t.Error(ok, err)
			}
		})
	}
	wg.Wait()
	if ok, err := d.SongLiked(ctx, "20"); ok || err != nil {
		t.Fatal("adding to a playlist changed likes", ok, err)
	}
	want := len(before.Songs) + 1
	for _, src := range [][2]string{{"playlist", "100"}, {"named", before.Name}} {
		c, err := d.Browse(ctx, "", src[0], src[1])
		if err != nil || len(c.Songs) != want || c.Songs[0].ID != "20" {
			t.Fatal(src, c, err)
		}
	}
	lists, err := d.Browse(ctx, "", "lists", "")
	if err != nil || len(lists.Lists) < 2 || lists.Lists[1].Count != want || !lists.Lists[1].Editable || lists.Lists[0].Editable {
		t.Fatal(lists, err)
	}
}

func TestDemoRejectsInvalidEdits(t *testing.T) {
	d := NewDemoLibrary()
	for _, id := range []string{"0", "01", "9999", "qq:123", ""} {
		if err := d.SetSongLiked(t.Context(), id, true); !errors.Is(err, ErrID) {
			t.Error(id, err)
		}
	}
	for _, list := range []string{"liked", "daily", "9999", "qq:100", ""} {
		if err := d.AddToPlaylist(t.Context(), "20", list); !errors.Is(err, ErrID) {
			t.Error(list, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := d.AddToPlaylist(ctx, "20", "100"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
