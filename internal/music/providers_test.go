package music

import (
	"context"
	"errors"
	"testing"

	"zaiting/internal/online"
)

type fixture struct {
	key               string
	acc               online.Account
	resolves, lookups int
	blocked           error
	empty             bool
	last              string
}

func fake(key string) *fixture {
	return &fixture{key: key, acc: online.Account{Linked: true, LinkedMS: 1, Name: "private"}}
}
func (p *fixture) Name() string            { return p.key }
func (p *fixture) Label() string           { return p.key }
func (p *fixture) Account() online.Account { return p.acc }
func (p *fixture) Resolve(_ context.Context, s Song) (string, error) {
	p.resolves++
	p.last = s.ID
	if p.blocked != nil {
		return "", p.blocked
	}
	return "full-" + p.key, nil
}
func (p *fixture) Browse(_ context.Context, _, _, q string) (Collection, error) {
	p.lookups++
	p.last = q
	if p.empty {
		return Collection{}, nil
	}
	return Collection{Lists: []List{{ID: "12"}}, Songs: []Song{{ID: "12", Title: "晴天", Artist: "周杰伦"}}}, nil
}
func TestStableProviderKeys(t *testing.T) {
	ctx := t.Context()
	ne, qq := fake(NetEase), fake("qq")
	all := NewServices("qq", ne, qq)
	for _, tc := range []struct{ key, provider string }{{"12", NetEase}, {"qq:12", "qq"}} {
		c, e := all.Browse(ctx, "home", "playlist", tc.key)
		if e != nil || c.Songs[0].ID != tc.key || c.Songs[0].Source != tc.provider || c.Lists[0].ID != tc.key || all.Provider(tc.provider).(*fixture).last != "12" {
			t.Fatal("lost platform", tc, c, e)
		}
		u, e := all.Resolve(ctx, Song{ID: tc.key})
		if e != nil || u != "full-"+tc.provider || all.Provider(tc.provider).(*fixture).last != "12" {
			t.Fatal("wrong resolver", tc)
		}
	}
	if _, e := Select(all, "qq").Browse(ctx, "", "song", "12"); !errors.Is(e, ErrID) {
		t.Fatal("provider conflict accepted")
	}
	if _, e := all.Resolve(ctx, Song{ID: "qq:12", Source: NetEase}); !errors.Is(e, ErrID) {
		t.Fatal("provider conflict accepted")
	}
	for _, bad := range []string{"", "0", "-1", "012", "netease:12", "qq:", "qq:../x", "qq:12:3", "QQ:4", "https://example.org", "unknown:3", "qq:x?a=1"} {
		if _, e := all.Resolve(ctx, Song{ID: bad}); e == nil {
			t.Fatal("accepted", bad)
		}
	}
	if all.Connections(false)[0].Name != "" || all.Connections(true)[1].Name != "private" {
		t.Fatal("account privacy")
	}
}
func TestFallbackIsOnlyForUnqualifiedRequests(t *testing.T) {
	ctx := t.Context()
	ne, qq := fake(NetEase), fake("qq")
	all := NewServices("", ne, qq)
	ne.blocked = online.ErrTrial
	s, e := Lookup(ctx, all, "me", "晴天", "周杰伦")
	if e != nil || s.ID != "qq:12" || ne.resolves != 1 || qq.resolves != 1 {
		t.Fatal(s, e)
	}
	u, e := all.Resolve(ctx, s)
	if e != nil || u != "full-qq" || qq.resolves != 1 {
		t.Fatal("discarded preflight")
	}
	if _, e = all.Resolve(ctx, s); e != nil || qq.resolves != 2 {
		t.Fatal("reused expired ticket")
	}
	if _, e = all.Resolve(ctx, Song{ID: "12"}); !errors.Is(e, online.ErrTrial) || qq.resolves != 2 {
		t.Fatal("manual identity changed")
	}
	ne.empty = true
	if _, e = Lookup(ctx, Select(all, NetEase), "me", "晴天", "周杰伦"); !errors.Is(e, ErrNoMatch) || qq.lookups != 1 {
		t.Fatal("explicit fallback", e)
	}
	all.Prefer("qq")
	s, e = Lookup(ctx, all, "me", "晴天", "周杰伦")
	if e != nil || s.ID != "qq:12" {
		t.Fatal(s, e)
	}
	qq.acc.LinkedMS++
	if _, e = all.Resolve(ctx, s); e != nil || qq.resolves != 4 {
		t.Fatal("old account audio reused")
	}
	qq.acc.Expired = true
	if all.Default() != NetEase || all.Preferred() != "qq" {
		t.Fatal("default selection")
	}
	if _, e = Select(all, "qq").Browse(ctx, "", "daily", ""); e == nil {
		t.Fatal("expired account")
	}
	if _, e = all.Resolve(ctx, s); e == nil {
		t.Fatal("stale track")
	}
	ne.acc.Linked = false
	if all.Default() != "" {
		t.Fatal("no services")
	}
}
