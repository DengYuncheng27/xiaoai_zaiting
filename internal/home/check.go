package home

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"time"
	"zaiting/internal/media"
	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/store"
)

// Check runs on the server, never over HTTP. It only prints counts and
// hardware, never a member ID, query, login, track, playlist name or URL.
// Deliberately leave File empty after Load to prevent session writes.
func Check(ctx context.Context, dir string, w io.Writer, probe bool) error {
	var ds []speaker
	if err := store.Load(filepath.Join(dir, "speakers.json"), &ds); err != nil {
		return err
	}
	fmt.Fprintf(w, "speakers=%d\n", len(ds))
	for _, d := range ds {
		fmt.Fprintf(w, "hardware=%s voice=%v\n", d.Hardware, d.Voice)
	}
	var members struct{ People []profile }
	if err := store.Load(filepath.Join(dir, "members.json"), &members); err != nil {
		return err
	}
	fmt.Fprintf(w, "members=%d\n", len(members.People))
	for i, m := range members.People {
		if !m.Admin {
			continue
		}
		n := &online.Netease{Client: &http.Client{Timeout: 10 * time.Second}, File: filepath.Join(dir, "cloud-"+m.ID+".json")}
		if err := n.Load(); err != nil {
			return fmt.Errorf("读取网易云会话失败")
		}
		n.File = ""
		fmt.Fprintf(w, "admin=%d linked=%v\n", i+1, n.Linked())
		if !n.Linked() {
			continue
		}
		songs, e := n.Daily(ctx)
		fmt.Fprintf(w, "daily=%d success=%v\n", len(songs), e == nil)
		if probe {
			lib := music.Household{Cloud: n}
			track, err := music.Lookup(ctx, lib, m.ID, "泡沫", "邓紫棋")
			fmt.Fprintf(w, "artist_match=%v cover=%v\n", err == nil, track.Cover != "")
			if err == nil {
				raw, err := n.Resolve(ctx, track)
				fmt.Fprintf(w, "full_track=%v\n", err == nil)
				if err == nil {
					clip, e := media.Open(ctx, raw)
					fmt.Fprintf(w, "media_ready=%v\n", e == nil)
					if e == nil {
						_, pos, e := clip.Position(ctx, 131000)
						fmt.Fprintf(w, "seek_alignment=%v\n", e == nil && pos >= 130950 && pos <= 131000)
						clip.Close()
					}
				}
			}
			c, e := lib.Browse(ctx, m.ID, "artist", "邓紫棋")
			fmt.Fprintf(w, "artist_list=%d success=%v\n", len(c.Songs), e == nil)
		}
		lists, e := n.MyPlaylists(ctx)
		fmt.Fprintf(w, "lists=%d success=%v\n", len(lists), e == nil)
		for _, l := range lists {
			if !l.Liked {
				continue
			}
			got, err := n.Playlist(ctx, l.ID)
			fmt.Fprintf(w, "liked_reported=%d liked_read=%d success=%v\n", l.Count, len(got.Songs), err == nil)
			break
		}
	}
	return nil
}
