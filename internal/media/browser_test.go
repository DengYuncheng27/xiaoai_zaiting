package media

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBrowserStreamsBelongToOneSession(t *testing.T) {
	var b Browsers
	audio := clip(100)
	path := b.Add("a", "session1", "tab1", audio)
	defer b.Revoke("a", "")
	serve := func(method, key, user, session, rng string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, key, nil)
		if rng != "" {
			r.Header.Set("Range", rng)
		}
		w := httptest.NewRecorder()
		b.Serve(w, r, user, session)
		if w.Code != code {
			t.Fatalf("got %d want %d", w.Code, code)
		}
		return w
	}
	for _, v := range [][2]string{{"a", "session2"}, {"b", "session1"}, {"", ""}} {
		serve("GET", path, v[0], v[1], "", 404)
	}
	w := serve("HEAD", path, "a", "session1", "", 200)
	if w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Content-Length") != "41700" {
		t.Fatal(w.Header())
	}
	w = serve("GET", path, "a", "session1", "bytes=1020-2021", 206)
	if !bytes.Equal(w.Body.Bytes(), audio.data[1020:2022]) || w.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatal(w.Header())
	}
	serve("GET", path, "a", "session1", "bytes=1-5,10-14", 404)
	serve("GET", path, "a", "session1", "bytes=50000-", 416)
	p2 := b.Add("a", "session2", "tab1", clip(100))
	p3 := b.Add("a", "session1", "tab1", clip(200))
	serve("GET", path, "a", "session1", "", 404)
	serve("GET", p3, "a", "session1", "", 200)
	b.Revoke("a", "session1")
	serve("GET", p3, "a", "session1", "", 404)
	serve("GET", p2, "a", "session2", "", 200)
	b.Revoke("a", "")
	serve("GET", p2, "a", "session2", "", 404)
}

func TestHouseholdDisconnectRevokesAllTabs(t *testing.T) {
	var b Browsers
	defer b.RevokeAll()
	first := b.Add("one", "s1", "tab", clip(20))
	second := b.Add("two", "s2", "tab", clip(20))
	check := func(path, who, sid string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		b.Serve(w, httptest.NewRequest("HEAD", path, nil), who, sid)
		if w.Code != want {
			t.Fatalf("got %d want %d", w.Code, want)
		}
	}
	b.Revoke("one", "s1")
	check(first, "one", "s1", 404)
	check(second, "two", "s2", 200)
	qq := b.AddFrom("two", "s2", "another", "qq", clip(20))
	b.RevokeProvider("qq")
	check(qq, "two", "s2", 404)
	check(second, "two", "s2", 200)
	first = b.Add("one", "s3", "tab", clip(20))
	b.RevokeAll()
	check(first, "one", "s3", 404)
	check(second, "two", "s2", 404)
}

func TestLimitAndExpiry(t *testing.T) {
	var b Browsers
	defer b.Revoke("u", "")
	oldest := b.Add("u", "session", "tab", clip(4))
	b.files[oldest].last = time.Now().Add(-time.Minute)
	for i := range 6 {
		b.Add("u", "session", fmt.Sprint(i), clip(4))
	}
	if len(b.files) != 6 || b.files[oldest] != nil {
		t.Fatal(len(b.files))
	}
	for key, f := range b.files {
		b.expire(key)
		if b.files[key] == nil {
			t.Fatal("premature expiry")
		}
		f.last = time.Now().Add(-browserLifetime)
		b.expire(key)
	}
	if len(b.files) != 0 {
		t.Fatal(len(b.files))
	}
}
