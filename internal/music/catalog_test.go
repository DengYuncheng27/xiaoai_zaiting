package music

import (
	"testing"
)

func TestPick(t *testing.T) {
	songs := []Song{{ID: "1", Title: "泡沫 (Live)", Artist: "G.E.M.邓紫棋"}, {ID: "2", Title: "泡沫", Artist: "其他歌手"}, {ID: "3", Title: "泡沫", Artist: "G.E.M.邓紫棋"}, {ID: "4", Title: "亲爱的你", Artist: "其他歌手"}}
	for _, c := range [][3]string{{"泡沫", "邓紫棋", "3"}, {"泡沫", "鄧紫棋", "3"}, {"泡沫", "邓子棋", "3"}, {"泡沫", "其他歌手", "2"}, {"泡沫 Live", "邓紫棋", "1"}, {"你", "亲爱", "4"}} {
		got, err := Pick(songs, c[0], c[1])
		if err != nil || got.ID != c[2] {
			t.Errorf("%v: got %v %v", c, got, err)
		}
	}
	if _, err := Pick(songs[:2], "泡沫", "邓紫棋"); err == nil {
		t.Fatal("did not ask for live")
	}
}
