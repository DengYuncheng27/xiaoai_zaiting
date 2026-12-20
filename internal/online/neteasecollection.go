package online

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

var errUnconfirmed = errors.New("网易云未能确认结果，请在网易云音乐中查看")

func validMusicID(id string) bool {
	v, err := strconv.ParseInt(id, 10, 64)
	return err == nil && v > 0 && strconv.FormatInt(v, 10) == id
}

// Keep a single session for the request and its confirmation. Never follow a
// different household login, expose the response body or replay a write.
func (n *Netease) collectionPost(ctx context.Context, cookie, path string, form url.Values, v any, code *int) error {
	if cookie == "" || cookie != n.cookie() {
		return ErrNotSigned
	}
	if cs, err := http.ParseCookie(cookie); err == nil {
		for _, c := range cs {
			if c.Name == "__csrf" {
				form.Set("csrf_token", c.Value)
			}
		}
	}
	_, err := n.post(ctx, path, form, cookie, v)
	switch {
	case n.cookie() != cookie:
		return ErrNotSigned
	case errors.Is(err, ErrLimited):
		return ErrLimited
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return errUnconfirmed
	}
	switch *code {
	case 200:
		return nil
	case 301, 401:
		return ErrNotSigned
	case 429, 460, 462:
		return ErrLimited
	case 0:
		return errUnconfirmed
	default:
		return httpError(*code)
	}
}

// SongLiked asks for just this track, even for very large libraries.
func (n *Netease) SongLiked(ctx context.Context, songID string) (bool, error) {
	return n.songLiked(ctx, n.cookie(), songID)
}

func (n *Netease) songLiked(ctx context.Context, cookie, songID string) (bool, error) {
	if !validMusicID(songID) {
		return false, ErrEmpty
	}
	var r struct {
		Code int
		Data []json.Number
		IDs  []json.Number
	}
	form := url.Values{"trackIds": {"[" + songID + "]"}}
	if err := n.collectionPost(ctx, cookie, "/api/song/like/check", form, &r, &r.Code); err != nil {
		return false, err
	}
	if r.Data != nil && r.IDs != nil {
		return false, errUnconfirmed
	}
	if r.Data == nil {
		r.Data = r.IDs
	}
	// An empty array is an explicit negative. A missing array, a null
	// entry or an unrelated song is not evidence of an unliked track.
	if r.Data != nil && len(r.Data) == 0 {
		return false, nil
	}
	if len(r.Data) == 1 && r.Data[0].String() == songID {
		return true, nil
	}
	return false, errUnconfirmed
}

// SetSongLiked changes the platform's heart and verifies the new state.
func (n *Netease) SetSongLiked(ctx context.Context, songID string, liked bool) error {
	if !validMusicID(songID) {
		return ErrEmpty
	}
	cookie := n.cookie()
	// Resolve the special playlist server-side. Never accept a client-supplied
	// playlist for removals or replay a rejected radio like.
	lists, err := n.myPlaylists(ctx, cookie)
	if err != nil {
		return err
	}
	var id string
	for _, l := range lists {
		if l.verifiedHeart {
			if id != "" {
				return errUnconfirmed
			}
			id = l.ID
		}
	}
	if id == "" {
		return ErrNoPlaylist
	}
	op := "add"
	if !liked {
		op = "del"
	}
	if err := n.editTrack(ctx, cookie, songID, id, op); err != nil {
		return err
	}
	got, err := n.songLiked(ctx, cookie, songID)
	if err != nil {
		return err
	}
	if got != liked {
		return errUnconfirmed
	}
	return nil
}

// SongInPlaylist checks all track IDs without fetching song details or
// applying the playback queue's limit of maxPlaylist tracks.
func (n *Netease) SongInPlaylist(ctx context.Context, songID, listID string) (bool, error) {
	return n.songInPlaylist(ctx, n.cookie(), songID, listID)
}

func (n *Netease) songInPlaylist(ctx context.Context, cookie, songID, listID string) (bool, error) {
	if !validMusicID(songID) || !validMusicID(listID) {
		return false, ErrNoPlaylist
	}
	var r struct {
		Code     int
		Playlist *struct {
			ID         int64
			TrackCount *int
			TrackIDs   []idOnly
		}
	}
	form := url.Values{"id": {listID}, "n": {"1"}, "s": {"0"}}
	if err := n.collectionPost(ctx, cookie, "/api/v6/playlist/detail", form, &r, &r.Code); err != nil {
		return false, err
	}
	p := r.Playlist
	if p == nil || strconv.FormatInt(p.ID, 10) != listID {
		return false, ErrNoPlaylist
	}
	target, _ := strconv.ParseInt(songID, 10, 64)
	seen := make(map[int64]bool, len(p.TrackIDs))
	for _, track := range p.TrackIDs {
		if track.ID == target {
			return true, nil
		}
		if track.ID <= 0 || seen[track.ID] {
			return false, errUnconfirmed
		}
		seen[track.ID] = true
	}
	if p.TrackCount == nil || p.TrackIDs == nil || len(p.TrackIDs) != *p.TrackCount {
		return false, errUnconfirmed
	}
	return false, nil
}

// AddToPlaylist adds a single song to a playlist already checked against
// MyPlaylists by the caller. No other playlist operation is exposed.
func (n *Netease) AddToPlaylist(ctx context.Context, songID, listID string) error {
	if !validMusicID(songID) || !validMusicID(listID) {
		return ErrNoPlaylist
	}
	cookie := n.cookie()
	if err := n.editTrack(ctx, cookie, songID, listID, "add"); err != nil {
		return err
	}
	present, err := n.songInPlaylist(ctx, cookie, songID, listID)
	if err != nil {
		return err
	}
	if !present {
		return errUnconfirmed
	}
	return nil
}

// Callers must verify membership after any ambiguous or successful response.
func (n *Netease) editTrack(ctx context.Context, cookie, songID, listID, op string) error {
	form := url.Values{"op": {op}, "pid": {listID}, "trackIds": {"[" + songID + "]"}, "imme": {"true"}}
	var r struct{ Code int }
	err := n.collectionPost(ctx, cookie, "/api/playlist/manipulate/tracks", form, &r, &r.Code)
	if r.Code == 502 || r.Code == 512 {
		return nil
	}
	return err
}
