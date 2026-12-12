package music

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"zaiting/internal/names"
	"zaiting/internal/online"
)

// Demo has no network, media or credentials. Its metadata is illustrative.
type Demo struct{}

var samples = [][4]string{
	{"晴天", "周杰伦", "叶惠美", "269"},
	{"成都", "赵雷", "无法长大", "328"},
	{"泡沫", "G.E.M.邓紫棋", "Xposed", "259"},
	{"日落大道", "梁博", "迷藏", "264"},
	{"晚风", "陈婧霏", "晚风", "250"},
	{"稻香", "周杰伦", "魔杰座", "223"},
	{"旅行的意义", "陈绮贞", "华丽的冒险", "244"},
	{"一万次悲伤", "逃跑计划", "世界", "254"},
	{"七里香", "周杰伦", "七里香", "299"},
	{"光年之外", "G.E.M.邓紫棋", "光年之外", "235"},
	{"安河桥", "宋冬野", "安和桥北", "251"},
	{"形容", "沈以诚", "形容", "231"},
	{"花海", "周杰伦", "魔杰座", "264"},
	{"南方姑娘", "赵雷", "赵小雷", "332"},
	{"慢冷", "梁静茹", "我好吗？", "279"},
	{"海阔天空", "Beyond", "乐与怒", "326"},
	{"小半", "陈粒", "小梦大半", "297"},
	{"夜曲", "周杰伦", "十一月的萧邦", "226"},
	{"乌梅子酱", "李荣浩", "纵横四海", "257"},
	{"风吹麦浪", "李健", "想念你", "223"},
}

func Sample(i int) Song {
	v := samples[i]
	t, _ := strconv.Atoi(v[3])
	return Song{ID: strconv.Itoa(i + 1), Title: v[0], Artist: v[1], Album: v[2], DurationMS: int64(t * 1000), Cover: "/art/" + strconv.Itoa(i%8) + ".svg"}
}
func (Demo) Browse(ctx context.Context, member, source, query string) (Collection, error) {
	c, err := NewDemoLibrary().Browse(ctx, member, source, query)
	for i := range c.Lists {
		c.Lists[i].Editable = false
	}
	return c, err
}

// DemoLibrary keeps edits in one demo instance, shared by its rooms and browsers.
type DemoLibrary struct {
	mu     sync.Mutex
	groups []demoShelf
}

type demoShelf struct {
	id, name string
	ids      []int
}

func NewDemoLibrary() *DemoLibrary {
	return &DemoLibrary{groups: []demoShelf{
		{"daily", "每日推荐", []int{3, 4, 6, 7, 8, 9, 13, 15, 11, 2, 0, 1}},
		{"liked", "我喜欢的音乐", []int{0, 2, 1, 5, 8, 3, 10, 15, 6}},
		{"100", "傍晚的散步", []int{4, 13, 3, 12, 11, 7, 15}},
		{"101", "厨房里的小音乐会", []int{5, 6, 19, 16, 18, 0, 3, 4}},
		{"102", "客厅的黑胶唱片", []int{7, 9, 10, 12, 14, 17}},
	}}
}

func (d *DemoLibrary) Browse(ctx context.Context, member, source, query string) (Collection, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := Collection{Name: "搜索结果"}
	for _, g := range d.groups {
		if source == "lists" && g.id != "daily" {
			l := List{ID: g.id, Name: g.name, Count: len(g.ids), Liked: g.id == "liked", Mine: true, Editable: g.id != "liked"}
			if len(g.ids) > 0 {
				l.Cover = Sample(g.ids[0]).Cover
			}
			c.Lists = append(c.Lists, l)
			c.Name = "我的歌单"
		}
		if (source == g.id && (source == "daily" || source == "liked")) || (source == "playlist" && g.id == query) || (source == "named" && g.name == query) {
			c.Name = g.name
			for _, i := range g.ids {
				c.Songs = append(c.Songs, Sample(i))
			}
			return c, nil
		}
	}
	if source == "lists" {
		return c, nil
	}
	if !slices.Contains([]string{"artist", "search", "song"}, source) {
		return c, ErrUnknown
	}
	for i := range samples {
		s := Sample(i)
		match := source == "song" && query == s.ID
		if source == "artist" && names.ArtistMatch(s.Artist, query) {
			c.Name = s.Artist + "的歌"
			match = true
		}
		if source == "search" {
			match = true
			for _, p := range strings.Fields(query) {
				if !strings.Contains(names.Norm(s.Title+s.Artist+s.Album), names.Norm(p)) {
					match = false
				}
			}
		}
		if match {
			c.Songs = append(c.Songs, s)
		}
	}
	if len(c.Songs) == 0 && source != "search" {
		return c, online.ErrEmpty
	}
	return c, nil
}

func (d *DemoLibrary) SongLiked(ctx context.Context, songID string) (bool, error) {
	return d.membership(ctx, songID, "liked", nil)
}

func (d *DemoLibrary) SetSongLiked(ctx context.Context, songID string, liked bool) error {
	_, err := d.membership(ctx, songID, "liked", &liked)
	return err
}

func (d *DemoLibrary) SongInPlaylist(ctx context.Context, songID, listID string) (bool, error) {
	if listID == "liked" {
		return false, ErrID
	}
	return d.membership(ctx, songID, listID, nil)
}

func (d *DemoLibrary) AddToPlaylist(ctx context.Context, songID, listID string) error {
	if listID == "liked" {
		return ErrID
	}
	add := true
	_, err := d.membership(ctx, songID, listID, &add)
	return err
}

// A nil target only reads membership. Samples are indexed from zero, songs from one.
func (d *DemoLibrary) membership(ctx context.Context, songID, listID string, target *bool) (bool, error) {
	id, err := strconv.Atoi(songID)
	if err != nil || id < 1 || id > len(samples) || strconv.Itoa(id) != songID || listID == "daily" {
		return false, ErrID
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	for i := range d.groups {
		g := &d.groups[i]
		if g.id != listID {
			continue
		}
		at := slices.Index(g.ids, id-1)
		if target == nil || *target == (at >= 0) {
			return at >= 0, nil
		}
		if *target {
			g.ids = slices.Insert(g.ids, 0, id-1)
		} else {
			g.ids = slices.Delete(g.ids, at, at+1)
		}
		return *target, nil
	}
	return false, ErrID
}
