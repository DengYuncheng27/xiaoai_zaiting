package home

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
	"zaiting/internal/media"
	"zaiting/internal/player"
)

func TestGroupSession(t *testing.T) {
	a, err := New(Config{Demo: true})
	if err != nil {
		t.Fatal(err)
	}
	send := func(path string, cmd any, want int) {
		t.Helper()
		var body []byte
		if cmd != nil {
			body, _ = json.Marshal(cmd)
		}
		w := request(t, a, path, string(body), "")
		if w.Code != want {
			t.Fatalf("%s %v: %d %s", path, cmd, w.Code, w.Body.String())
		}
	}
	ctx := t.Context()
	first, second := a.room("living"), a.room("study")
	user := a.members.profiles()[0]
	start := func(p *player.Room) {
		t.Helper()
		if e := p.Do(ctx, user.ID, player.Action{Kind: "resume"}); e != nil {
			t.Fatal(e)
		}
	}
	start(first)
	start(second)
	send("group", nil, 200)
	base := groupEdit{Members: []string{"living", "study"}, Source: "living", Revision: first.Status().Revision, Play: true}
	for _, ids := range [][]string{nil, {}, {""}, {"study"}, {"living", "living"}, {"living", "local"}, {"living", "other"}} {
		bad := base
		bad.Members = ids
		send("group", bad, 409)
	}
	stale := base
	stale.Revision++
	send("group", stale, 409)
	if !first.Status().Playing || !second.Status().Playing {
		t.Fatal("invalid edit interrupted a speaker")
	}
	send("group", base, 200)
	g := a.group
	if g == nil || !g.room.Status().Playing || first.Status().Playing || second.Status().Playing {
		t.Fatal("wrong active outputs")
	}
	one, two := first.Snapshot(), second.Snapshot()
	if diff := g.room.Status().Position - one.Position; diff < 0 || diff > 500 {
		t.Fatal("group lost source position", diff)
	}
	if len(a.speakers) != 2 || a.room(g.id) != g.room {
		t.Fatal("temporary group must not be bound as hardware")
	}
	send("queue?room="+g.id, nil, 200)
	send("action", object{"room": "living", "kind": "resume"}, 409)
	send("group", base, 409)
	send("action", object{"room": g.id, "kind": "volume", "value": 25}, 200)
	send("action", object{"room": g.id, "kind": "volume", "source": "study", "value": 11}, 200)
	if g.demoLevels["living"] != 25 || g.demoLevels["study"] != 11 || g.room.Status().Volume != 18 {
		t.Fatal(g.demoLevels)
	}
	send("action", object{"room": g.id, "kind": "volume", "source": "unknown", "value": 1}, 409)
	send("action", object{"room": g.id, "kind": "seek", "value": 10000}, 200)
	send("action", object{"room": g.id, "kind": "pause"}, 200)
	if g.room.Status().Playing || g.room.Status().Position < 10000 {
		t.Fatal("pause lost progress")
	}
	send("action", object{"room": g.id, "kind": "resume"}, 200)
	old := g.room.Status().Current.Song.ID
	d := a.speakers[1]
	if e := a.voiceAction(ctx, d, second, user.ID, heard{action: player.Action{Kind: "next"}, stamp: time.Now().UnixMilli()}); e != nil {
		t.Fatal(e)
	}
	if g.room.Status().Current.Song.ID == old {
		t.Fatal("voice command did not affect shared queue")
	}
	send("group", groupEdit{Group: "another", Members: []string{}}, 409)
	send("group", groupEdit{Group: g.id, Members: []string{}}, 200)
	if a.group != nil || a.room(g.id) != nil || g.room.Status().Playing {
		t.Fatal("stale group")
	}
	send("action", object{"room": g.id, "kind": "resume"}, 404)
	if !reflect.DeepEqual(one, first.Snapshot()) || !reflect.DeepEqual(two, second.Snapshot()) {
		t.Fatal("member state changed with group")
	}
}

func TestGroupCanKeepOneSpeaker(t *testing.T) {
	a, _ := New(Config{Demo: true})
	ctx := t.Context()
	seed := a.room("living").Status()
	cmd := groupEdit{Members: []string{"living", "study"}, Source: "living", Revision: seed.Revision, Play: true}
	if err := a.changeGroup(ctx, "demo", cmd); err != nil {
		t.Fatal(err)
	}
	old := a.group
	for _, act := range []player.Action{{Kind: "next"}, {Kind: "seek", Value: 34567}, {Kind: "volume", Source: "living", Value: 13}} {
		if err := a.action(ctx, old.id, "demo", act); err != nil {
			t.Fatal(err)
		}
	}
	q := old.room.Snapshot()
	// Even if the playlist advanced while the panel was open, removing a
	// speaker should not go back to the previous song or drop the next one.
	edit := groupEdit{Group: old.id, Source: old.id, Revision: seed.Revision, Members: []string{"living"}}
	if err := a.changeGroup(ctx, "demo", edit); err != nil {
		t.Fatal(err)
	}
	one := a.group
	s := one.room.Status()
	if one.room != old.room || one.id == old.id || !s.Playing || s.Position < q.Position || s.Volume != 13 || !reflect.DeepEqual(q.Queue, one.room.Snapshot().Queue) {
		t.Fatal("single member lost the active player, position, level or queue")
	}
	if err := a.changeGroup(ctx, "demo", edit); err == nil {
		t.Fatal("stale edit accepted")
	}
	if err := a.action(ctx, "living", "demo", player.Action{Kind: "pause"}); err == nil {
		t.Fatal("member played independently")
	}
	if err := a.action(ctx, "study", "demo", player.Action{Kind: "resume"}); err != nil {
		t.Fatal("removed speaker locked", err)
	}
	if err := a.action(ctx, one.id, "demo", player.Action{Kind: "pause"}); err != nil {
		t.Fatal(err)
	}
	paused := one.room.Snapshot()
	edit = groupEdit{Group: one.id, Source: one.id, Members: []string{"living", "study"}, Play: true}
	if err := a.changeGroup(ctx, "demo", edit); err != nil {
		t.Fatal(err)
	}
	if a.group.room != one.room || a.group.room.Status().Playing || a.room("study").Status().Playing || a.group.room.Status().Position != paused.Position || !reflect.DeepEqual(a.group.room.Snapshot().Queue, paused.Queue) {
		t.Fatal("adding a speaker restarted a paused queue")
	}
}

func TestGroupCanStartWithOneAndStopExplicitly(t *testing.T) {
	a, _ := New(Config{Demo: true})
	ctx := t.Context()
	r := a.room("study")
	original := r.Snapshot()
	edit := groupEdit{Members: []string{"study"}, Source: "study", Revision: original.Revision, Play: true}
	if err := a.changeGroup(ctx, "demo", edit); err != nil {
		t.Fatal(err)
	}
	g := a.group
	if !g.room.Status().Playing || len(g.members) != 1 || g.members[0] != "study" {
		t.Fatal("single speaker missing")
	}
	if err := a.changeGroup(ctx, "demo", groupEdit{Group: g.id, Members: []string{}}); err != nil {
		t.Fatal(err)
	}
	if a.group != nil || !reflect.DeepEqual(original, r.Snapshot()) {
		t.Fatal("individual queue was overwritten")
	}
}

func TestGroupNoSender(t *testing.T) {
	a, err := New(Config{Demo: true})
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.Demo = false
	if _, err = a.available(t.Context()); err == nil {
		t.Fatal("missing sender")
	}
	a.cfg.Demo = true
	a.cfg.PairOnly = true
	if a.canGroup() {
		t.Fatal("pair-only group")
	}
	if w := request(t, a, "group", `{"members":["living","study"]}`, ""); w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestGroupOnlyEndsForCurrentProvider(t *testing.T) {
	a, err := New(Config{Demo: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ key, playing, other string }{
		{"123", "netease", "qq"},
		{"qq:song1", "qq", "netease"},
	} {
		s := a.room("living").Snapshot()
		s.Queue.Current.Song.ID = test.key
		g := &playGroup{id: "current", members: []string{"living", "study"}, room: player.Shared(a.lib, nil, s)}
		a.group = g
		a.revokeGroupProvider(test.other)
		if a.group != g {
			t.Fatal("another platform login change interrupted the current group")
		}
		a.revokeGroupProvider(test.playing)
		if a.group != nil {
			t.Fatal("current provider disconnected but audio remained active")
		}
	}
}

func TestGroupGuestSnapshot(t *testing.T) {
	a, _ := New(Config{Demo: true})
	edit := groupEdit{Members: []string{"living", "study"}, Source: "study", Revision: a.room("study").Status().Revision}
	if err := a.changeGroup(t.Context(), "demo", edit); err != nil {
		t.Fatal(err)
	}
	if a.group.room.Status().Playing {
		t.Fatal("unexpected autoplay")
	}
	view := a.group.view(profile{ID: guestID})
	if view["player"].(player.Status).Current.Owner != "" {
		t.Fatal("guest saw owner")
	}
	if a.group.room.Status().Current.Owner == "" {
		t.Fatal("cleared original owner")
	}
}

func TestGroupEditMembership(t *testing.T) {
	a, _ := New(Config{Demo: true})
	ctx := t.Context()
	a.speakers = append(a.speakers, speaker{ID: "third", Name: "第三台"})
	a.players["third"], _ = player.Open(a.lib, nil, "")
	original := a.room("living")
	edit := groupEdit{Source: "living", Revision: original.Status().Revision, Members: []string{"living", "study"}, Play: true}
	if err := a.changeGroup(ctx, "demo", edit); err != nil {
		t.Fatal(err)
	}
	before := a.group
	if err := a.action(ctx, before.id, "demo", player.Action{Kind: "volume", Source: "study", Value: 10}); err != nil {
		t.Fatal(err)
	}
	if err := a.action(ctx, before.id, "demo", player.Action{Kind: "pause"}); err != nil {
		t.Fatal(err)
	}
	// This edit was opened before pause and arrives after it.
	edit.Source, edit.Group = before.id, before.id
	edit.Members = []string{"study", "third"}
	if err := a.changeGroup(ctx, "demo", edit); err != nil {
		t.Fatal(err)
	}
	now := a.group
	if now.room.Status().Playing || now.room.Status().Volume != 21 || now.id == before.id || now.demoLevels["study"] != 10 || !reflect.DeepEqual(before.room.Snapshot().Queue, now.room.Snapshot().Queue) {
		t.Fatal("membership edit lost queue, volume or pause")
	}
	if err := a.action(ctx, "living", "demo", player.Action{Kind: "resume"}); err != nil {
		t.Fatal("old member still locked", err)
	}
	if err := a.action(ctx, before.id, "demo", player.Action{Kind: "resume"}); err == nil {
		t.Fatal("old group became active again")
	}
	a.endGroup(before)
	if a.group != now {
		t.Fatal("stale cleanup dropped replacement")
	}
	a.speakers = a.speakers[:2]
	a.endGroup(now)
	if a.group != nil {
		t.Fatal("removed speaker still in group")
	}
}

func TestGroupRollbackBeforeCast(t *testing.T) {
	a, _ := New(Config{Demo: true})
	ctx := t.Context()
	one, two := a.room("living"), a.room("study")
	if err := one.Do(ctx, "demo", player.Action{Kind: "resume"}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/devices" {
			t.Error("unexpected sender command")
		}
		fmt.Fprint(w, `{"devices":["living","study","unbound"]}`)
	}))
	defer srv.Close()
	a.cfg.Demo = false
	a.cfg.MiPlay, _ = media.NewMiPlay(srv.URL, strings.Repeat("k", 32))
	ids, err := a.available(ctx)
	if err != nil || !reflect.DeepEqual(ids, []string{"living", "study"}) {
		t.Fatal("unexpected device list", err)
	}
	before := one.Snapshot()
	// The music account is unlinked, so preparing the shared track fails.
	err = a.changeGroup(ctx, "demo", groupEdit{Source: "living", Revision: before.Revision, Members: ids, Play: true})
	if err == nil || a.group != nil || !one.Status().Playing || two.Status().Playing || !reflect.DeepEqual(before.Queue, one.Snapshot().Queue) {
		t.Fatal("unexpected rollback result", err)
	}
}
