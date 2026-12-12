package home

import (
	"context"
	"errors"
	"strings"
	"testing"
	"zaiting/internal/music"
	"zaiting/internal/online"
)

// Native IDs deliberately collide. The playback source, not the household
// preference, must determine which service sees a request.
type testEdits struct {
	music.Provider
	name         string
	linked       int64
	changed      []string
	denied, fail bool
}

func (p *testEdits) Name() string            { return p.name }
func (p *testEdits) Account() online.Account { return online.Account{Linked: true, LinkedMS: p.linked} }
func (p *testEdits) Browse(_ context.Context, _, source, _ string) (music.Collection, error) {
	if source != "lists" {
		return music.Collection{}, errors.New("unexpected lookup")
	}
	return music.Collection{Lists: []music.List{
		{ID: "1", Name: "mine", Mine: true, Editable: !p.denied, Owner: "private"},
		{ID: "2", Name: "someone else", Editable: true},
		{ID: "3", Name: "heart", Mine: true, Editable: true, Liked: true},
		{ID: "4", Name: "readonly", Mine: true},
	}}, nil
}
func (p *testEdits) SongLiked(context.Context, string) (bool, error) { return true, nil }
func (p *testEdits) SongInPlaylist(_ context.Context, song, list string) (bool, error) {
	return song == "23" && list == "1", nil
}
func (p *testEdits) SetSongLiked(_ context.Context, song string, liked bool) error {
	kind := "unlike:"
	if liked {
		kind = "like:"
	}
	p.changed = append(p.changed, kind+song)
	if p.fail {
		return errors.New("写入未确认")
	}
	return nil
}
func (p *testEdits) AddToPlaylist(_ context.Context, song, list string) error {
	p.changed = append(p.changed, song+"->"+list)
	return nil
}

func TestSongSaveSourceAndPermissions(t *testing.T) {
	a, err := New(Config{Dir: t.TempDir(), Origin: origin})
	if err != nil {
		t.Fatal(err)
	}
	netease := &testEdits{name: "netease", linked: 11}
	qq := &testEdits{name: "qq", linked: 12}
	a.services = music.NewServices("netease", netease, qq)
	a.lib = a.services
	const like = `{"song":"qq:23","liked":true,"linked_ms":12}`
	const add = `{"song":"qq:23","list":"qq:1","linked_ms":12}`
	const read = "song-save?song=qq:23&linked_ms=12"
	ask := func(cookie, path, body string, want int) string {
		t.Helper()
		w := request(t, a, path, body, cookie)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", path, body, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	ask("", "song-save", like, 401)
	admin, err := a.members.signin(keys{Name: "owner", Password: "test-password", Setup: a.members.code}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	owner := cookieName + "=" + admin
	ask(owner, "guest-access", `{"enabled":true}`, 200)
	ask(owner, "members", `{"name":"member","password":"test-password"}`, 200)
	token, err := a.members.signin(keys{Name: "member", Password: "test-password"}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	member := cookieName + "=" + token
	ask("", read, "", 200)
	ask("", "song-save", like, 403)
	ask("", "song-save", add, 403)
	a.cfg.PairOnly = true
	ask(owner, "song-save", like, 403)
	a.cfg.PairOnly = false
	for _, bad := range []string{
		`{}`, `{"song":"23","liked":true}`, `{"song":"23","linked_ms":11}`,
		`{"song":"23","linked_ms":11,"liked":null}`, `{"song":"23","linked_ms":11,"liked":true,"list":"1"}`,
		`{"song":"qq:23","linked_ms":12,"list":"1"}`, `{"song":"23","linked_ms":11,"list":"qq:1"}`,
		`{"song":"qq:23","linked_ms":12,"list":"qq:1","op":"del"}`,
	} {
		ask(member, "song-save", bad, 400)
	}
	for _, id := range []string{"2", "3", "4", "5"} {
		ask(member, "song-save", strings.Replace(add, "qq:1", "qq:"+id, 1), 403)
	}
	if result := ask(member, read+"&lists=1", "", 200); !strings.Contains(result, `"id":"qq:1"`) || strings.Contains(result, "private") || strings.Count(result, `"id"`) != 1 {
		t.Fatal(result)
	}
	if !strings.Contains(ask(member, read+"&list=qq:1", "", 200), `"present":true`) {
		t.Fatal("wrong membership")
	}
	qq.denied = true
	ask(owner, "song-save", add, 403) // cached lists must not authorize writes
	qq.denied = false
	qq.linked++
	ask(member, "song-save", like, 409)
	ask(member, "song-save", add, 409)
	qq.linked--
	a.saves.write.Lock()
	ask(owner, "song-save", like, 409)
	a.saves.write.Unlock()
	ask(member, "song-save", like, 200)
	ask(member, "song-save", add, 200)
	ask(owner, "song-save", `{"song":"23","linked_ms":11,"liked":false}`, 200)
	qq.fail = true
	ask(member, "song-save", like, 502)
	if strings.Join(qq.changed, ",") != "like:23,23->1,like:23" || strings.Join(netease.changed, ",") != "unlike:23" {
		t.Fatal(qq.changed, netease.changed)
	}
}
