package online

import "strings"

// Audio hosts are checked both on initial resolution and on redirects. This
// allowlist is independent of the provider's API and cookie domains.
func AudioOrigin(host string) string {
	h := strings.ToLower(host)
	switch {
	case strings.HasSuffix(h, ".music.126.net") || h == "music.163.com" || strings.HasSuffix(h, ".music.163.com"):
		return "https://music.163.com/"
	case strings.HasSuffix(h, ".stream.qqmusic.qq.com") || strings.HasSuffix(h, ".tc.qq.com"):
		return "https://y.qq.com/"
	}
	return ""
}
