package media

import (
	"net/http/httptest"
	"testing"
)

func TestCompleteSpeakerTransfer(t *testing.T) {
	h := &Hub{}
	for _, offset := range []int64{0, 417} {
		c := clip(100)
		l := h.Publish(c, offset)
		request := func(method, span string) {
			r := httptest.NewRequest(method, l.URL, nil)
			if span != "" {
				r.Header.Set("Range", span)
			}
			h.ServeHTTP(httptest.NewRecorder(), r)
		}
		request("HEAD", "")
		request("GET", "bytes=-64")
		request("GET", "bytes=0-2047")
		request("GET", "bytes=0-2047")
		request("GET", "bytes=2049-")
		if l.fullySent() {
			t.Fatal("a partial transfer was treated as complete")
		}
		request("GET", "bytes=2048-")
		if !l.fullySent() {
			t.Fatal("two consecutive ranges should count as a full transfer")
		}
		l.Drop()
		l = h.Publish(c, offset)
		if l.fullySent() {
			t.Fatal("reused a previous transfer")
		}
		request("GET", "")
		if !l.fullySent() {
			t.Fatal("complete response not recognized")
		}
		l.Drop()
	}
}
