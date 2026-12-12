package diagnostic

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHistoryVisibilityAndSnapshots(t *testing.T) {
	var log Log
	c := log.Begin(t.Context(), "private-owner", "小爱语音", "立即插播")
	Song(c, "泡沫", "G.E.M.邓紫棋")
	Start(c, "music", "查询", "")
	before := log.List("private-owner", false)
	if len(before) != 1 || before[0].State != "pending" || before[0].Steps[0].State != "ok" || len(log.List("guest", false)) != 0 {
		t.Fatal(before)
	}
	Note(c, "匹配")
	Start(c, "output", "等待取流", "")
	Warn(c, "超时")
	Start(c, "send", "重新推送", "")
	End(c, "无法连接")
	Note(c, "忽略结束后更新")
	End(c, "")
	after := log.List("guest", true)[0]
	if after.State != "error" || after.Error != "无法连接" || after.Steps[2].State != "warn" || after.Steps[3].State != "error" || after.Steps[1].Detail != "匹配" || before[0].Steps[1].Detail != "" {
		t.Fatal(after)
	}
	var ms int64
	for _, s := range after.Steps {
		if s.At != ms || s.MS < 0 {
			t.Fatal(after)
		}
		ms += s.MS
	}
	b, _ := json.Marshal(after)
	if ms != after.MS || strings.Contains(string(b), "private-owner") {
		t.Fatal(string(b))
	}
	for range Keep + 2 {
		End(log.Begin(t.Context(), "guest", "网页", "暂停"), "")
	}
	all := log.List("guest", false)
	if len(all) != Keep || all[0].ID != Keep+3 || all[Keep-1].ID != 4 {
		t.Fatal(all)
	}
}

func TestConcurrentReading(t *testing.T) {
	var log Log
	c := log.Begin(t.Context(), "one", "网页", "下一首")
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 25 {
				_ = log.List("one", false)
				Song(c, "歌名", "歌手")
				time.Sleep(time.Microsecond)
			}
		})
	}
	for range 20 {
		Start(c, "output", "取流", "")
	}
	wg.Wait()
	End(c, "")
	if r := log.List("one", false)[0]; len(r.Steps) != 21 || r.State != "ok" {
		t.Fatal(r)
	}
}
