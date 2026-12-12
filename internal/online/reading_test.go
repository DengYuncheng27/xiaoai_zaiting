package online

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReadSongMetadata(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Method != "GET" {
			t.Error("metadata requests must be anonymous and read-only")
		}
		switch r.URL.Path {
		case "/api/song/lyric":
			q := r.URL.Query()
			if q.Get("id") != "42" {
				t.Error("wrong song")
			}
			for _, key := range []string{"lv", "kv", "tv", "yv", "ytv"} {
				if q.Get(key) != "-1" {
					t.Errorf("uncached lyric request sent %s=%q", key, q.Get(key))
				}
			}
			w.Write([]byte(`{"code":200,"lrc":{"lyric":"[00:03.40]测试 "},"tlyric":{"lyric":"[00:03.40]test"},"yrc":{"lyric":" [3500,800](3500,120,0)测(3620,680,0)试 "},"ytlrc":{"lyric":"[00:03.50]test"}}`))
		case "/api/v1/resource/hotcomments/R_SO_4_42":
			if r.URL.Query().Get("offset") != "16" {
				t.Error("bad page")
			}
			w.Write([]byte(`{"code":200,"total":330,"hasMore":true,"hotComments":[{"commentId":9223372036854775806,"content":"  A < B ","likedCount":8,"user":{"nickname":"匿名","avatarUrl":"http://p1.music.126.net/art.png?x=y"},"beReplied":[{"content":"一条回复","user":{"nickname":"听众"}}]},{"commentId":3,"content":null}]}`))
		case "/api/v1/resource/comments/R_SO_4_42":
			w.Write([]byte(`{"code":200,"total":42,"more":false,"comments":[{"commentId":8,"content":"最新","user":{"nickname":"N","avatarUrl":"https://bad.invalid/track"}}]}`))
		default:
			t.Errorf("bad path %s", r.URL.Path)
		}
	}))
	defer s.Close()
	n := Netease{Base: s.URL, Client: s.Client()}
	n.ses.Cookie = "session=not-for-public-apis"
	l, err := n.LyricsFor(t.Context(), 42)
	if err != nil || l.Original != "[00:03.40]测试" || l.Translation != "[00:03.40]test" {
		t.Fatal(l, err)
	}
	if l.YRC != "[3500,800](3500,120,0)测(3620,680,0)试" || l.YTranslation != "[00:03.50]test" {
		t.Fatal("lost word or translation timestamps")
	}
	hot, err := n.CommentsFor(t.Context(), 42, true, 16)
	if err != nil || len(hot.Items) != 1 || hot.Next != 18 || hot.Total != 330 {
		t.Fatal(hot, err)
	}
	c := hot.Items[0]
	if c.Text != "A < B" || c.Reply != "听众　一条回复" || c.ID != "9223372036854775806" || c.Likes != 8 || c.Avatar != "https://p1.music.126.net/art.png?param=72y72" {
		t.Fatal(c)
	}
	fresh, err := n.CommentsFor(t.Context(), 42, false, 0)
	if err != nil || fresh.Next != 0 || len(fresh.Items) != 1 || fresh.Items[0].Text != "最新" || fresh.Items[0].Avatar != "" {
		t.Fatal(fresh, err)
	}
}

func TestOptionalWordLyrics(t *testing.T) {
	for _, tc := range []struct {
		body                     string
		hasWords, missing, music bool
	}{
		{`{"code":200,"yrc":{"lyric":"[500,240](500,240,0)字"}}`, true, false, false},
		{`{"code":200,"yrc":null,"lrc":{"lyric":"[00:02]句"}}`, false, false, false},
		{`{"code":200,"uncollected":true,"yrc":{"lyric":" "}}`, false, true, false},
		{`{"code":200,"nolyric":true,"yrc":{"lyric":"无效"}}`, false, false, true},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(tc.body))
		}))
		n := Netease{Base: s.URL, Client: s.Client()}
		l, err := n.LyricsFor(t.Context(), 42)
		s.Close()
		if err != nil || (l.YRC != "") != tc.hasWords || l.CanMatch != tc.missing || l.Instrumental != tc.music {
			t.Fatal(l, err)
		}
	}
}
func TestBadSongResponses(t *testing.T) {
	for _, v := range []struct {
		body    string
		failure error
	}{
		{`{"code":405}`, ErrLimited}, {`{"code":-460}`, ErrLimited}, {`{"code":500}`, ErrReading}, {"not JSON", ErrReading},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(v.body)) }))
		n := Netease{Base: s.URL, Client: s.Client()}
		_, err := n.LyricsFor(t.Context(), 42)
		s.Close()
		if err != v.failure {
			t.Fatal(v, err)
		}
	}
	for _, s := range []string{"javascript:alert(1)", "https://p1.music.126.net.evil.invalid/a", "http://other@p1.music.126.net/a", "https://p4.music.126.net:81/x"} {
		if avatarURL(s) != "" {
			t.Fatal("unsafe avatar")
		}
	}
}
