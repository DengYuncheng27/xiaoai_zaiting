//go:build windows

package player

import (
	"fmt"
	"syscall"
	"testing"
)

func TestPersistDiskFullMessage(t *testing.T) {
	r, _ := demo(t)
	r.save = func(string, any) error { return fmt.Errorf("write failed: %w", syscall.Errno(112)) }
	r.Save()
	if got := r.Status().Problem; got != "进度无法保存，数据目录所在磁盘空间不足" {
		t.Fatalf("disk full notice = %q", got)
	}
	r.save = func(string, any) error { return nil }
	r.Save()
	if got := r.Status().Problem; got != "" {
		t.Fatalf("expected disk full notice to clear on recovery, got %q", got)
	}
}
