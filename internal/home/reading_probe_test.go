//go:build neteaseprobe

package home

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zaiting/internal/online"
)

// Optional integration check. No music session, speaker or private volume.
func TestPublicSongReading(t *testing.T) {
	a := &App{}
	for _, path := range []string{"lyrics?id=233931", "comments?id=233931&sort=hot", "comments?id=233931&sort=new", "comments?id=233931&sort=hot&offset=16"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/"+path, nil)
		data, code, e := a.readingAPI(req)
		if code != 200 || e != nil {
			t.Fatalf("status %d (%v)", code, e)
		}
		switch result := data.(type) {
		case online.Lyrics:
			if !strings.Contains(result.Original, "[00:") {
				t.Fatal("no timestamp")
			}
			t.Log("timed lyrics available")
		case online.Discussion:
			if len(result.Items) == 0 || result.Items[0].Text == "" || result.Next == 0 {
				t.Fatal("missing comments or pagination")
			}
			t.Logf("comment count=%d, next=%d", len(result.Items), result.Next)
		default:
			t.Fatal("unexpected format")
		}
	}
}
