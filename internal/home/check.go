package home

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
	"zaiting/internal/media"
	"zaiting/internal/music"
	"zaiting/internal/online"
	"zaiting/internal/player"
	"zaiting/internal/qq"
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
	var cloud *online.Netease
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
		cloud = n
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
	return checkQQ(ctx, dir, w, probe, cloud)
}

func checkQQ(ctx context.Context, dir string, w io.Writer, probe bool, cloud *online.Netease) error {
	c, err := qq.OpenReadOnly(dir, os.Getenv("ZAITING_QQ_API"))
	if err != nil {
		return err
	}
	acc := c.Account()
	fmt.Fprintf(w, "qq_linked=%v expired=%v\n", acc.Linked, acc.Expired)
	if !acc.Linked || acc.Expired {
		return nil
	}
	lib := music.NewServices("qq", c)
	for _, src := range []string{"daily", "lists", "liked"} {
		col, e := lib.Browse(ctx, "", src, "")
		fmt.Fprintf(w, "qq_%s=%d success=%v\n", src, len(col.Songs)+len(col.Lists), e == nil)
	}
	if !probe {
		return nil
	}
	if cloud != nil {
		// The same parser, permission check and MP3 reader as speech,
		// without constructing a Xiaomi client or changing any room.
		all := music.NewServices(music.NetEase, music.Household{Cloud: cloud}, c)
		for _, sample := range []struct{ label, phrase string }{
			{"studio", "用QQ音乐播放华晨宇的异类"},
			{"live", "用QQ音乐播放华晨宇的异类现场版"},
		} {
			checkVoice(ctx, w, all, sample.label, sample.phrase)
		}
	}
	song, e := music.Lookup(ctx, lib, "", "晴天", "周杰伦")
	fmt.Fprintf(w, "qq_artist_match=%v cover=%v\n", e == nil, song.Cover != "")
	if e != nil {
		return nil
	}
	_, mid, _ := music.SplitID(song.ID)
	words, e := c.Lyrics(ctx, mid)
	fmt.Fprintf(w, "qq_lyrics=%v\n", e == nil && words.Original != "")
	hot, e := c.Comments(ctx, mid, true, 0)
	fmt.Fprintf(w, "qq_comments=%v\n", e == nil && len(hot.Items) > 0)
	url, e := lib.Resolve(ctx, song)
	fmt.Fprintf(w, "qq_full_track=%v trial=%v\n", e == nil, errors.Is(e, online.ErrTrial))
	if e != nil {
		// A member-only sample might not be playable on a free account.
		col, err := lib.Browse(ctx, "", "daily", "")
		if err != nil {
			return nil
		}
		for i, it := range col.Songs {
			if i >= 8 {
				break
			}
			if it.Member || it.DurationMS < 60000 {
				continue
			}
			url, e = lib.Resolve(ctx, it)
			if e == nil {
				break
			}
		}
		fmt.Fprintf(w, "qq_alternate_full=%v\n", e == nil)
		if e != nil {
			return nil
		}
	}
	clip, e := media.Open(ctx, url)
	fmt.Fprintf(w, "qq_media_ready=%v\n", e == nil)
	if e == nil {
		defer clip.Close()
		_, pos, e := clip.Position(ctx, 37000)
		fmt.Fprintf(w, "qq_seek_alignment=%v\n", e == nil && pos >= 36950 && pos <= 37000)
	}
	return nil
}

func checkVoice(ctx context.Context, w io.Writer, all *music.Services, label, phrase string) {
	action, err := player.Interpret(phrase)
	if err != nil || action.Provider != "qq" || action.Source != "request" {
		fmt.Fprintf(w, "voice_%s_intent=false\n", label)
		return
	}
	song, err := all.VoiceSong(ctx, "", action.Provider, music.Song{Title: action.Query, Artist: action.Artist})
	ready := false
	if err == nil {
		if raw, e := all.Resolve(ctx, song); e == nil {
			if c, e := media.Open(ctx, raw); e == nil {
				defer c.Close()
				_, pos, e := c.Position(ctx, 131000)
				ready = e == nil && pos > 130950
			}
		}
	}
	fmt.Fprintf(w, "voice_%s_ready=%v alternate=%v unclaimed=%v\n", label, ready, ready && song.Source != action.Provider, errors.Is(err, music.ErrUnclaimed))
}
