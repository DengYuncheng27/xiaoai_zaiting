// Package wordlyric reads optional, recording-specific word timestamps.
// A failure here must never delay platform lyrics or audio delivery.
package wordlyric

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"
)

const base = "https://raw.githubusercontent.com/amll-dev/amll-ttml-db/main/"
const maxSize = 768 << 10

var netease = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
var qq = regexp.MustCompile(`^[a-zA-Z0-9]{14}$`)

func key(provider, id string) (folder, meta string) {
	switch {
	case provider == "netease" && netease.MatchString(id):
		return "ncm-lyrics", "ncmMusicId"
	case provider == "qq" && qq.MatchString(id):
		return "qq-lyrics", "qqMusicId"
	}
	return "", ""
}

func Supported(provider, id string) bool {
	_, meta := key(provider, id)
	return meta != ""
}

// Source never receives the household HTTP client, credentials or cookies.
// RoundTripper is only set for isolated tests.
type Source struct{ Transport http.RoundTripper }

var ErrUnavailable = errors.New("暂时没有可用的社区逐字歌词")

func (s Source) Read(ctx context.Context, provider, id string) (Track, error) {
	folder, meta := key(provider, id)
	if folder == "" {
		return Track{}, ErrUnavailable
	}
	client := http.Client{Transport: s.Transport, Timeout: 4500 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+folder+"/"+id+".ttml", nil)
	if err != nil {
		return Track{}, ErrUnavailable
	}
	req.Header.Set("User-Agent", "Zaiting-lyrics/1")
	resp, err := client.Do(req)
	if err != nil {
		return Track{}, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return Track{}, nil
	}
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxSize {
		return Track{}, ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil || len(data) > maxSize {
		return Track{}, ErrUnavailable
	}
	return parse(data, meta, id)
}
