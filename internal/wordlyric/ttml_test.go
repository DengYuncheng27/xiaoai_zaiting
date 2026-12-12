package wordlyric

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

const fixture = `<tt xmlns="http://www.w3.org/ns/ttml" xmlns:amll="urn:amll" xmlns:m="urn:metadata">
 <head><metadata>
  <amll:meta key="ncmMusicId" value="123"/><amll:meta key="ncmMusicId" value="456"/>
  <amll:meta key="qqMusicId" value="000000000abcDE"/>
  <amll:meta key="ttmlAuthorGithubLogin" value="example"/>
 </metadata></head>
 <body><div>
  <p begin="00:01" end="00:08.861"><span begin="00:01.176" end="00:02">Lan</span><span begin="00:02" end="00:03.7">terns</span> <span begin="00:03.749" end="00:04.753">glow</span><span m:role="x-translation" xml:lang="zh-CN">灯火亮起</span><span m:role="x-roman">deng</span><span m:role="x-bg"><span begin="00:04" end="00:04.5">啊</span></span></p>
  <p begin="00:08.861" end="00:11"><span begin="8861ms" end="9.03s">夜</span><span begin="9.1s" end="00:00:10.30">&lt;风&gt;</span></p>
 </div></body></tt>`

func TestExactCueTimes(t *testing.T) {
	v, err := parse([]byte(fixture), "ncmMusicId", "456")
	if err != nil || len(v.Lines) != 2 || v.Author != "example" {
		t.Fatal(v, err)
	}
	l := v.Lines[0]
	if len(l.Words) != 3 || l.Text != "Lanterns glow" || l.Translation != "灯火亮起" || l.Words[1].Text != "terns " || l.At != 1176 || l.Words[2].At != 3749 || l.End != 4753 {
		t.Fatal(l)
	}
	if l.Background == nil || l.Background.Text != "啊" || l.Background.At != 4000 {
		t.Fatal(l.Background)
	}
	m := v.Lines[1]
	if m.At != 8861 || m.End != 10300 || m.Text != "夜<风>" || m.Words[1].At != 9100 {
		t.Fatal(m)
	}
	if _, err = parse([]byte(fixture), "qqMusicId", "000000000abcDE"); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidOrWrongRecord(t *testing.T) {
	for _, xml := range []string{
		"<html/>", fixture[:len(fixture)-6], "<!DOCTYPE tt>" + fixture,
		strings.ReplaceAll(fixture, "ncmMusicId", "other"), strings.ReplaceAll(fixture, "456", "457"),
		strings.ReplaceAll(fixture, "begin=", "unknown="),
		strings.ReplaceAll(fixture, "Lan", strings.Repeat("x", 4100)),
		strings.Repeat(" ", maxSize+1),
	} {
		if track, e := parse([]byte(xml), "ncmMusicId", "456"); e == nil || len(track.Lines) != 0 {
			t.Fatal("accepted invalid score")
		}
	}
	for _, raw := range []string{"", "NaN", "-1", "00:60.2", "00:00:60", "-100ms", "24:30:00", "1.5.6"} {
		if _, ok := millis(raw); ok {
			t.Errorf("accepted %q", raw)
		}
	}
}

type roundTrip func(r *http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAnonymousFixedSource(t *testing.T) {
	calls := 0
	src := Source{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.String() != base+"ncm-lyrics/123.ttml" && r.URL.String() != base+"qq-lyrics/000000000abcDE.ttml" || len(r.Cookies()) > 0 || r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != "" {
			t.Fatal("unexpected destination or credentials")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fixture))}, nil
	})}
	for _, pair := range [][2]string{{"netease", "123"}, {"qq", "000000000abcDE"}} {
		v, e := src.Read(t.Context(), pair[0], pair[1])
		if e != nil || len(v.Lines) != 2 {
			t.Fatal(e)
		}
	}
	for _, pair := range [][2]string{{"other", "123"}, {"qq", "../123"}, {"netease", "00"}, {"netease", "123?foo"}, {"netease", "-1"}, {"qq", "123"}} {
		if _, e := src.Read(t.Context(), pair[0], pair[1]); e == nil {
			t.Fatal(pair)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestRejectRedirectsAndLargeResponses(t *testing.T) {
	for _, code := range []int{200, 302, 404, 429} {
		hits := 0
		src := Source{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			hits++
			return &http.Response{StatusCode: code, Header: http.Header{"Location": {"https://invalid.example"}}, Body: io.NopCloser(strings.NewReader(fixture + strings.Repeat(" ", maxSize)))}, nil
		})}
		v, err := src.Read(t.Context(), "netease", "123")
		if hits != 1 || len(v.Lines) != 0 || (err == nil) != (code == 404) {
			t.Fatal(code, hits, err)
		}
	}
}
