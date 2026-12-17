package player

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"zaiting/internal/music"
	"zaiting/internal/online"
)

type identityLibrary struct {
	testPlatform
	id    string
	stamp int64
	read  []string
}

func (p *identityLibrary) Account() online.Account {
	return online.Account{Linked: true, LinkedMS: p.stamp}
}
func (p *identityLibrary) Browse(ctx context.Context, member, source, query string) (music.Collection, error) {
	p.read = append(p.read, member+"-"+source)
	return p.Demo.Browse(ctx, member, source, query)
}
func (p *identityLibrary) Resolve(_ context.Context, song music.Song) (string, error) {
	return p.id + "-" + song.ID, nil
}

type identityDevice struct {
	dummy
	lib *music.Services
}

func (d *identityDevice) Push(ctx context.Context, it Item, pos int64, _ bool) (Delivery, error) {
	raw, err := d.lib.For(it.Owner).ResolveBound(ctx, it.Song, it.LinkedMS)
	if err != nil {
		return Delivery{SourceFailed: true}, err
	}
	d.pushed = append(d.pushed, raw)
	return Delivery{Offset: pos}, nil
}

func identityRoom(t *testing.T) (*Room, *identityDevice, *identityLibrary, *identityLibrary) {
	t.Helper()
	a := &identityLibrary{testPlatform: testPlatform{name: music.NetEase}, id: "A", stamp: 99}
	b := &identityLibrary{testPlatform: testPlatform{name: music.NetEase}, id: "B", stamp: 99}
	home, other := music.NewServices("", a), music.NewServices("", b)
	home.SetMemberResolver(func(owner string) *music.Services {
		switch owner {
		case "A":
			return home
		case "B":
			return other
		}
		return nil
	})
	d := &identityDevice{lib: home}
	d.status = Feedback{Finished: true}
	room, err := Open(home, d, filepath.Join(t.TempDir(), "queue.json"))
	if err != nil {
		t.Fatal(err)
	}
	return room, d, a, b
}

func TestIdentityBookingThenPlaylistAndDaily(t *testing.T) {
	ctx := t.Context()
	r, d, a, b := identityRoom(t)
	run := func(id string, act Action) {
		t.Helper()
		if err := r.Do(ctx, id, act); err != nil {
			t.Fatal(err)
		}
	}
	run("A", Action{Kind: "play", Query: "1"})
	run("B", Action{Kind: "enqueue", Query: "2"})
	run("A", Action{Kind: "enqueue", Query: "2"})
	if q := r.Snapshot().Queue; q.Current.Owner != "A" || len(q.Next) != 1 || q.Next[0].Owner != "B" || q.DailyFor != "A" || q.DailyLinkedMS != 99 {
		t.Fatal("duplicate request stole the booking or the original list", q)
	}
	run("A", Action{Kind: "pause"})
	restored, err := Open(d.lib, d, r.path)
	if err != nil {
		t.Fatal(err)
	}
	r = restored
	now := time.Now()
	r.now = func() time.Time { return now }
	run("B", Action{Kind: "resume"})
	finish(t, r, &now)
	if r.Status().Current.Owner != "B" {
		t.Fatal("wrong owner during booking")
	}
	finish(t, r, &now)
	if r.Status().Current.Owner != "A" || !slices.Equal(d.pushed, []string{"A-1", "A-1", "B-2", "A-4"}) || !slices.Contains(a.read, "A-daily") || slices.Contains(b.read, "B-daily") {
		t.Fatal("daily handoff lost original identity", d.pushed, a.read, b.read)
	}
	run("B", Action{Kind: "play", Query: "4"})
	finish(t, r, &now)
	if !slices.Equal(d.pushed[4:], []string{"B-4", "A-5"}) || r.Status().Current.Owner != "A" {
		t.Fatal("same song must be resolved again for the active requester", d.pushed)
	}
}

func TestChangedBindingNeverClaimsOldQueue(t *testing.T) {
	ctx := t.Context()
	r, d, a, b := identityRoom(t)
	if err := r.Do(ctx, "A", Action{Kind: "start", Source: "daily"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Voice(ctx, "B", Action{Kind: "enqueue", Source: "request", Query: "成都"}, 0); err != nil {
		t.Fatal(err)
	}
	b.stamp++
	now := time.Now()
	r.now = func() time.Time { return now }
	finish(t, r, &now)
	if !slices.Equal(d.pushed, []string{"A-4", "A-5"}) || !slices.Equal(b.read, []string{"B-search"}) {
		t.Fatal("stale booking played or fell back through voice", d.pushed, b.read)
	}
	a.stamp++
	if err := r.Do(ctx, "B", Action{Kind: "seek", Value: 4000}); !errors.Is(err, music.ErrBinding) || len(d.pushed) != 2 {
		t.Fatal("stale buffered song was reused after relinking", err)
	}
}

func TestChangedBindingBlocksContinuation(t *testing.T) {
	for _, action := range []Action{{Kind: "play", Query: "1"}, {Kind: "start", Source: "mix"}} {
		r, _, a, _ := identityRoom(t)
		if err := r.Do(t.Context(), "A", action); err != nil {
			t.Fatal(err)
		}
		q := r.Snapshot().Queue
		q.Next = nil
		a.stamp++
		n := len(a.read)
		if err := r.advance(t.Context(), &q); !errors.Is(err, music.ErrBinding) || n != len(a.read) {
			t.Fatal("old queue loaded a new account's recommendations", action, err, a.read)
		}
	}
}
