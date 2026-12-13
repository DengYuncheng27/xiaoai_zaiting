package intent

import (
	"regexp"
	"strings"
)

// Xiao AI applies the level itself. These phrases are only hints about
// a brief interruption, never commands for the web remote to execute.
const (
	level  = "(?:一半|(?:百分之)?[0零〇]*[1-9一二两三四五六七八九十百][0-9零〇一二两三四五六七八九十百]*(?:档|格|级)?)"
	amount = "(?:一点点|一?点儿?|一些|一下|一格|一档|两格|些)"
	volume = "(?:声音|音量)"
	adjust = "(?:调|调整|调节|设置|设|开|改|变|加|减|增加|降低|提高|增大|减小|增|降|升|调高|调低|调大|调小|加大|开大|开小|放大|放小|关小)"
)

var volumeChange = regexp.MustCompile("^(?:给我|帮我)?(?:把|将)?(?:你的?|音箱的?|音乐的?|歌的?)?(?:再|稍微)?" +
	"(?:" + volume + "(?:再|稍微|太)?(?:" + adjust + "?(?:到|至|为|成)?(?:" + level + "|最?[大小高低](?:" + amount + "|了)?)|" + adjust + amount + ")" +
	"|" + adjust + amount + "?" + volume + amount + "?" +
	"|(?:调|开|放|说)?[大小](?:声" + amount + "|" + amount + "声儿?|" + amount + volume + ")" +
	"|调[大小高低]" + amount + "|取消静音|解除静音|恢复音量|恢复声音)$")

func VolumeAdjustment(query string) bool {
	return volumeChange.MatchString(strings.Join(strings.Fields(normalize(query)), ""))
}
