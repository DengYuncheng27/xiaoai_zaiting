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
	c := log.Begin(t.Context(), "private-owner", "文字点歌", "立即插播")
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

func TestVoiceShortcutMatchesSharedHistory(t *testing.T) {
	var log Log
	ctx := log.Begin(t.Context(), "owner", "小爱语音", "立即插播")
	Heard(ctx, "播放七里香", 1250*time.Millisecond)
	guest := log.List("guest", false)
	pending := log.LatestVoice()
	if len(guest) != 1 || pending == nil || guest[0].ID != pending.ID || guest[0].When != pending.When || pending.Heard != "播放七里香" || pending.State != "pending" {
		t.Fatal(guest, pending)
	}
	Start(ctx, "send", "推送音频", "")
	FailStep(ctx)
	Start(ctx, "output", "小爱系统声音", "已恢复扬声器")
	End(ctx, "无法连接")
	web := log.Begin(t.Context(), "owner", "网页", "暂停")
	Heard(web, "不该写入", 0)
	End(web, "")
	latest := log.LatestVoice()
	guest = log.List("guest", false)
	if len(guest) != 1 || guest[0].Steps[0].MS < 1250 || guest[0].MS < guest[0].Steps[0].MS {
		t.Fatal("voice delivery time missing from replay", guest)
	}
	if latest == nil || latest.ID != pending.ID || latest.State != "error" || pending.State != "pending" || len(guest) != 1 || guest[0].Steps[1].State != "error" || guest[0].Steps[2].State != "ok" {
		t.Fatal(guest, latest)
	}
	for range Keep - 1 {
		End(log.Begin(t.Context(), "owner", "网页", "暂停"), "")
	}
	if log.LatestVoice() != nil || len(log.List("guest", false)) != 0 {
		t.Fatal("voice summary outlived its trace")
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
