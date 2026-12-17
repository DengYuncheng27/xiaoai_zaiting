package music

import (
	"context"
	"errors"
	"testing"

	"zaiting/internal/online"
)

type relinkingProvider struct{ *fixture }

func (p relinkingProvider) Browse(ctx context.Context, member, source, q string) (Collection, error) {
	c, err := p.fixture.Browse(ctx, member, source, q)
	p.acc.LinkedMS++
	return c, err
}

func TestMemberLibrariesAndPreparedTracks(t *testing.T) {
	ctx := t.Context()
	// IDs and login times are intentionally identical across the two accounts.
	a, b := fake(NetEase), fake(NetEase)
	household := NewServices(NetEase, a, fake("qq"))
	personal := NewServices(NetEase, b)
	unbound := fake(NetEase)
	unbound.acc.Linked = false
	empty := NewServices("", unbound)
	household.SetMemberResolver(func(owner string) *Services {
		switch owner {
		case "A":
			return household
		case "B":
			return personal
		case "C":
			return empty
		}
		return nil
	})
	for _, owner := range []string{"C", "unknown"} {
		if _, err := household.Browse(ctx, owner, "daily", ""); !errors.Is(err, online.ErrNotSigned) {
			t.Fatal("unbound identity saw household library", owner, err)
		}
		if _, err := household.VoiceSong(ctx, owner, "", Song{Title: "晴天"}); !errors.Is(err, ErrUnclaimed) {
			t.Fatal("unbound identity used household voice fallback", owner, err)
		}
	}
	if _, err := Select(household, "qq").Browse(ctx, "B", "liked", ""); !errors.Is(err, ErrProvider) {
		t.Fatal("read a household-only provider", err)
	}
	if _, err := Lookup(ctx, Select(household, NetEase), "B", "晴天", ""); err != nil || a.lookups != 0 || b.lookups != 1 {
		t.Fatal("text lookup used a different account", err)
	}
	song, err := household.VoiceSong(ctx, "B", "qq", Song{Title: "晴天"})
	if err != nil || song.LinkedMS != 1 || b.resolves != 1 || a.resolves != 0 {
		t.Fatal("wrong voice preflight", song, err)
	}
	if _, err = household.For("A").ResolveBound(ctx, song, 1); err != nil || a.resolves != 1 {
		t.Fatal("other identity consumed B's preflight", err)
	}
	if _, err = household.For("B").ResolveBound(ctx, song, 1); err != nil || b.resolves != 1 {
		t.Fatal("lost B's preflight", err)
	}
	b.acc.LinkedMS++
	if _, err = household.For("B").ResolveBound(ctx, song, 1); !errors.Is(err, ErrBinding) || b.resolves != 1 {
		t.Fatal("used a new login for a stale queue item", err)
	}
	late := NewServices(NetEase, relinkingProvider{b})
	if _, err = late.Browse(ctx, "B", "lists", ""); !errors.Is(err, ErrBinding) {
		t.Fatal("late playlist response crossed a login", err)
	}
}

func TestMemberMixUsesOnlyItsOwnDiscovery(t *testing.T) {
	a, b := mixFixture(), mixFixture()
	b.pool = online.Discovery{Top: fixtures(300, 1)}
	b.stamp = 88
	all, personal := NewServices(NetEase, a), NewServices(NetEase, b)
	all.SetMemberResolver(func(owner string) *Services {
		if owner == "B" {
			return personal
		}
		return all
	})
	c, err := Mix(t.Context(), all, "B", "", nil)
	if err != nil || len(c.Songs) != 1 || c.Songs[0].ID != "300" || c.Songs[0].LinkedMS != 88 || a.checks != 0 || b.checks != 1 {
		t.Fatal("station selected another identity", c, err)
	}
}
