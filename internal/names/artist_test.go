package names

import "testing"

func TestDottedArtistInitials(t *testing.T) {
	for _, tc := range []struct {
		credit, want string
		match        bool
	}{
		{"G.E.M.邓紫棋", "邓紫棋", true},
		{"G.E.M.邓紫棋", "GEM邓紫棋", true},
		{"甲 / Ｇ．Ｅ．Ｍ． 鄧紫棋", "邓紫棋", true},
		{"A.B.C林小雨 (Rain)", "林小雨", true},
		{"A.B.C林小雨 (Rain)", "Rain", true},
		{"G.E.M.邓紫棋", "紫棋", false},
		{"G.E.M.邓紫棋", "GEM", false},
		{"DJ邓紫棋", "邓紫棋", false},
		{"邓紫棋模仿秀", "邓紫棋", false},
		{"G.E.M.邓紫棋翻唱", "邓紫棋", false},
	} {
		if ArtistMatch(tc.credit, tc.want) != tc.match || SameArtist(tc.credit, tc.want) != tc.match {
			t.Errorf("%q and %q: want match=%v", tc.credit, tc.want, tc.match)
		}
	}
}
