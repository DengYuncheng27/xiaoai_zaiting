package qq

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"zaiting/internal/music"
)

// The companion accepts a decimal tid of at most 15 digits, never a directory ID.
var writableTID = regexp.MustCompile(`^[1-9][0-9]{0,14}$`)
var errUnconfirmed = errors.New("QQ 音乐未能确认操作结果，请刷新后核对")

func (c *Client) SongLiked(ctx context.Context, songID string) (bool, error) {
	if !mid.MatchString(songID) {
		return false, music.ErrID
	}
	var result struct {
		Code  int
		Type  string
		Items []struct{ ID, Status string }
	}
	q := url.Values{"type": {"song"}, "ids": {songID}}
	if err := c.private(ctx, "/user/subscription-status", q, &result); err != nil {
		return false, err
	}
	if result.Code != 200 || result.Type != "song" || len(result.Items) != 1 || result.Items[0].ID != songID {
		return false, ErrRequest
	}
	switch result.Items[0].Status {
	case "subscribed":
		return true, nil
	case "not-subscribed":
		return false, nil
	default:
		return false, ErrRequest
	}
}

// Resolve the numeric ID from the exact MID. Pin the session across this
// lookup, the single POST, and any verification so a relink cannot redirect it.
func (c *Client) writeID(ctx context.Context, token, songID string) (int64, error) {
	if token == "" {
		return 0, ErrLogin
	}
	if c.readOnly {
		return 0, ErrRequest
	}
	t, err := c.detail(ctx, songID)
	if err != nil {
		return 0, err
	}
	id, err := t.ID.Int64()
	if err != nil || id <= 0 || id > 1<<53-1 {
		return 0, ErrRequest
	}
	return id, nil
}

func (c *Client) post(ctx context.Context, token, path string, input, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return ErrRequest
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.addr+path, bytes.NewReader(body))
	if err != nil {
		return ErrRequest
	}
	req.Header.Set("Content-Type", "application/json")
	if token == "" || c.token() != token {
		return ErrLogin
	}
	err = c.do(req, token, output)
	if c.token() != token {
		return ErrLogin
	}
	if err != nil {
		return errUnconfirmed
	}
	return nil
}

func (c *Client) SetSongLiked(ctx context.Context, songID string, liked bool) error {
	token := c.token()
	id, err := c.writeID(ctx, token, songID)
	if err != nil {
		return err
	}
	input := map[string]any{"song": map[string]any{"id": id, "mid": songID, "type": 0}, "liked": liked}
	var result struct {
		Code  int
		Liked *bool
	}
	if err := c.post(ctx, token, "/user/song/like", input, &result); err != nil {
		return err
	}
	// The pinned single-song handler verifies the MID and reads back the state.
	if result.Code != 200 || result.Liked == nil || *result.Liked != liked {
		return errUnconfirmed
	}
	return nil
}

func (c *Client) AddToPlaylist(ctx context.Context, songID, listID string) error {
	if !writableTID.MatchString(listID) {
		return music.ErrID
	}
	token := c.token()
	id, err := c.writeID(ctx, token, songID)
	if err != nil {
		return err
	}
	// The companion checks this tid against the account's ordinary owned
	// directories on every write. It never accepts a client-supplied dirId.
	input := map[string]any{"tid": listID, "op": "add", "songs": []map[string]int64{{"id": id, "type": 0}}}
	var result struct {
		Code         int
		Changed      *bool
		Verification struct{ Status string }
	}
	if err := c.post(ctx, token, "/user/playlist/tracks", input, &result); err != nil {
		return err
	}
	if result.Code != 200 || result.Changed == nil {
		return errUnconfirmed
	}
	if *result.Changed || result.Verification.Status == "present" {
		return nil
	}
	// A no-op alone does not prove membership. The built-in verification
	// only checks the first 100 songs, so look further on an ambiguous result.
	if result.Verification.Status == "unknown" {
		found, err := c.songInPlaylist(ctx, token, songID, listID)
		if errors.Is(err, ErrLogin) {
			return ErrLogin
		}
		if err == nil && found {
			return nil
		}
	}
	return errUnconfirmed
}

func (c *Client) SongInPlaylist(ctx context.Context, songID, listID string) (bool, error) {
	return c.songInPlaylist(ctx, c.token(), songID, listID)
}

func (c *Client) songInPlaylist(ctx context.Context, token, songID, listID string) (bool, error) {
	if !writableTID.MatchString(listID) || !mid.MatchString(songID) {
		return false, music.ErrID
	}
	q := url.Values{"tid": {listID}, "limit": {strconv.Itoa(pageSize)}}
	seen := make(map[string]bool)
	offset, total, complete := 0, -1, true
	for range maxSongs / pageSize {
		if token == "" || c.token() != token {
			return false, ErrLogin
		}
		q.Set("offset", strconv.Itoa(offset))
		var page struct {
			Code  int
			Total *int
			More  *bool
			Songs []struct{ Mid, SongMid string }
		}
		if err := c.get(ctx, "/user/playlist-detail", q, token, &page); err != nil {
			return false, err
		}
		if c.token() != token {
			return false, ErrLogin
		}
		if page.Code != 200 || page.Songs == nil || page.More == nil || page.Total == nil || len(page.Songs) > pageSize {
			return false, ErrRequest
		}
		if *page.Total < 0 || total >= 0 && total != *page.Total {
			return false, ErrRequest
		}
		total = *page.Total
		previous := len(seen)
		for _, song := range page.Songs {
			id := song.Mid
			if id == "" {
				id = song.SongMid
			} else if song.SongMid != "" && id != song.SongMid {
				complete = false
				continue
			}
			if id == songID {
				return true, nil
			}
			if !mid.MatchString(id) || seen[id] {
				complete = false
			}
			seen[id] = true
		}
		offset += len(page.Songs)
		if !*page.More && complete && offset == total {
			return false, nil
		}
		if !*page.More || len(seen) == previous || offset >= total {
			break
		}
	}
	// Truncated, malformed or overlapping pages cannot establish absence.
	return false, ErrRequest
}
