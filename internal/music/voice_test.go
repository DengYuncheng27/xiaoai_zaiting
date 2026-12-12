package music

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"zaiting/internal/diagnostic"
	"zaiting/internal/online"
)

type voiceProvider struct {
	*fixture
	songs           []Song
	page            map[string][]Song
	deny            map[string]error
	tried, searches []string
}

func voiceSource(id string, songs ...Song) *voiceProvider {
	return &voiceProvider{fixture: fake(id), songs: songs, deny: map[string]error{}}
}
func (p *voiceProvider) Browse(ctx context.Context, _, source, q string) (Collection, error) {
	p.searches = append(p.searches, q)
	if page, ok := p.page[q]; ok {
		return Collection{Songs: page}, nil
	}
	return Collection{Songs: p.songs}, nil
}
func (p *voiceProvider) Resolve(ctx context.Context, song Song) (string, error) {
	p.tried = append(p.tried, song.ID)
	if err := p.deny[song.ID]; err != nil {
		return "", err
	}
	return "full-" + p.key + song.ID, nil
}

func TestVoicePrefersNamedServiceThenChecksAuthorizedRecording(t *testing.T) {
	track := Sample(2)
	first := track
	first.ID = "abc"
	first.Artist = "邓紫棋"
	first.DurationMS -= 950
	ne, qq := voiceSource(NetEase, track), voiceSource("qq", first)
	qq.deny["abc"] = &NoFullTrack{Platform: "QQ 音乐", MayNeedMembership: true}
	s := NewServices(NetEase, ne, qq)
	want := Song{Title: "泡沫", Artist: "邓紫棋"}
	log := diagnostic.Log{}
	ctx := log.Begin(t.Context(), "member", "小爱语音", "点歌")
	got, err := s.VoiceSong(ctx, "member", "qq", want)
	if err != nil || got.ID != "3" || got.Source != NetEase || !slices.Equal(qq.tried, []string{"abc"}) || !slices.Equal(ne.tried, []string{"3"}) {
		t.Fatal(got, err, qq.tried, ne.tried)
	}
	raw, err := s.Resolve(ctx, got)
	if err != nil || raw != "full-netease3" || len(ne.tried) != 1 {
		t.Fatal("lost single-use permission check")
	}
	steps := log.List("member", false)[0].Steps
	if !slices.ContainsFunc(steps, func(st diagnostic.Step) bool {
		return st.State == "warn" && strings.Contains(st.Detail, "没有可用整曲")
	}) {
		t.Fatal(steps)
	}
	delete(qq.deny, "abc")
	got, err = s.VoiceSong(ctx, "member", "qq", want)
	if err != nil || got.ID != "qq:abc" || len(ne.tried) != 1 {
		t.Fatal("ignored named service", got, err)
	}
	qq.acc.Expired = true
	got, err = s.VoiceSong(ctx, "member", "qq", want)
	if err != nil || got.ID != "3" || len(qq.tried) != 2 || s.Preferred() != NetEase {
		t.Fatal("expired account", got, err)
	}
}

func TestVoiceSecondEditionAndCandidateBudget(t *testing.T) {
	track := Sample(1)
	dupe := track
	dupe.ID = "12"
	bad := track
	bad.Title += " (Live)"
	bad.ID = "14"
	ne := voiceSource(NetEase, track, track, bad, dupe)
	ne.deny[track.ID] = online.ErrTrial
	s := NewServices("", ne)
	got, err := s.VoiceSong(t.Context(), "", "", Song{Title: track.Title})
	if err != nil || got.ID != dupe.ID || !slices.Equal(ne.tried, []string{"2", "12"}) || len(ne.searches) != 1 {
		t.Fatal(got, err, ne.tried, ne.searches)
	}
	ne.tried = nil
	for _, id := range []string{"15", "16", "17", "18"} {
		x := track
		x.ID = id
		ne.songs = append(ne.songs, x)
		ne.deny[id] = online.ErrNoAudio
	}
	ne.deny["12"] = online.ErrRestricted
	_, err = s.VoiceSong(t.Context(), "", "", Song{Title: "成都"})
	if !errors.Is(err, ErrUnclaimed) || len(ne.tried) != voiceCandidates {
		t.Fatal("unbounded retries", ne.tried, err)
	}
}

func TestVoiceKeepsRecordingAcrossSearchPages(t *testing.T) {
	live := Song{ID: "first", Title: "异类 (Live)", Artist: "华晨宇", Album: "唱游天下 第8期", DurationMS: 250000}
	qq := voiceSource("qq", live)
	qq.deny["first"] = online.ErrRestricted
	studio := Song{ID: "7", Title: "异类", Artist: "华晨宇", Album: "异类", DurationMS: 208092}
	right := live
	right.ID = "9"
	right.Album = "唱游天下 第八期"
	right.DurationMS = 250086
	wrong := right
	wrong.ID = "8"
	wrong.Artist = "另一位歌手"
	ne := voiceSource(NetEase, studio, wrong)
	ne.page = map[string][]Song{"异类 唱游天下": {right}}
	all := NewServices(NetEase, ne, qq)
	got, err := all.VoiceSong(t.Context(), "", "qq", Song{Title: "异类现场版", Artist: "华晨宇"})
	if err != nil || got.ID != "9" || !slices.Equal(ne.tried, []string{"9"}) || !slices.Equal(ne.searches, []string{"异类 华晨宇", "异类 唱游天下"}) {
		t.Fatal(got, err, ne.tried, ne.searches)
	}
	_, _ = all.Resolve(t.Context(), got)
	ne.deny["9"] = online.ErrNoAudio
	got, err = all.VoiceSong(t.Context(), "", "qq", Song{Title: "异类现场版", Artist: "华晨宇"})
	if !errors.Is(err, ErrUnclaimed) || got.ID != "" || !slices.Equal(ne.tried, []string{"9", "9"}) {
		t.Fatal("replaced an explicit live version", got, err, ne.tried)
	}
}

func TestVoiceAnchorsAnAmbiguousTitleAndNeverReusesFailedID(t *testing.T) {
	track := Sample(1)
	qq := voiceSource("qq", track)
	qq.deny["2"] = online.ErrRestricted
	wrong := track
	wrong.Artist = "同名歌的歌手"
	ne := voiceSource(NetEase, wrong)
	all := NewServices("qq", ne, qq)
	_, err := all.VoiceSong(t.Context(), "", "", Song{Title: "成都"})
	if !errors.Is(err, ErrUnclaimed) || len(ne.tried) != 0 {
		t.Fatal("changed singer", err)
	}
	wanted := track
	wanted.ID = "qq:2"
	wanted.Source = "qq"
	qq.tried = nil
	_, err = all.VoiceSong(t.Context(), "", "", wanted)
	if !errors.Is(err, ErrUnclaimed) || len(qq.tried) != 0 {
		t.Fatal("retried original", err, qq.tried)
	}
	ne.songs = []Song{track}
	n := len(qq.searches)
	got, err := all.VoiceSong(t.Context(), "", "", wanted)
	if err != nil || got.ID != "2" || len(qq.searches) != n {
		t.Fatal("should check the other account first", got, err)
	}
}

func TestSameRecording(t *testing.T) {
	song := Sample(2)
	for _, tc := range []struct {
		label  string
		change func(*Song)
		ok     bool
	}{
		{"alias", func(x *Song) { x.Artist = "邓紫棋"; x.DurationMS += 900 }, true},
		{"another release", func(x *Song) { x.Album = "精选集" }, true},
		{"remix", func(x *Song) { x.Title += " (Remix)" }, false},
		{"karaoke album", func(x *Song) { x.Album = "伴奏合集" }, false},
		{"new edition", func(x *Song) { x.Title += " (重生版)" }, false},
		{"near title", func(x *Song) { x.Title = "泡沫啊" }, false},
		{"another artist", func(x *Song) { x.Artist = "未点名的歌手" }, false},
		{"duet", func(x *Song) { x.Artist += "/另一人" }, false},
		{"too short", func(x *Song) { x.DurationMS -= 9000 }, false},
		{"missing metadata", func(x *Song) { x.DurationMS = 0; x.Album = "" }, false},
	} {
		other := song
		tc.change(&other)
		if SameRecording(song, other) != tc.ok || SameRecording(other, song) != tc.ok {
			t.Error(tc.label)
		}
	}
	duet := song
	duet.Artist = "华晨宇/杨宗纬"
	swap := duet
	swap.Artist = "杨宗纬、华晨宇"
	if !SameRecording(duet, swap) {
		t.Fatal("equivalent credits rejected")
	}
}
