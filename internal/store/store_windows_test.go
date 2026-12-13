package store

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestPublishDuringWindowsFileContention(t *testing.T) {
	for _, tc := range []struct {
		name     string
		failures []error
		attempts int
		want     int
	}{
		{"brief lock", []error{syscall.ERROR_ACCESS_DENIED, syscall.Errno(32), nil}, 3, 76000},
		{"still locked", []error{syscall.ERROR_ACCESS_DENIED}, 6, 1000},
		{"already exists", []error{os.ErrExist}, 1, 1000},
		{"unrelated error", []error{os.ErrInvalid}, 1, 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "room.json")
			if err := Save(path, 1000); err != nil {
				t.Fatal(err)
			}
			attempts := 0
			var source string
			err := save(path, 76000, func(tmp, dst string) error {
				if attempts == 0 {
					source = tmp
				}
				if tmp != source || dst != path {
					t.Fatal("retried with a different file")
				}
				failure := tc.failures[min(attempts, len(tc.failures)-1)]
				attempts++
				if failure == nil {
					return os.Rename(tmp, dst)
				}
				return &os.LinkError{Op: "rename", Old: tmp, New: dst, Err: failure}
			})
			if attempts != tc.attempts || !errors.Is(err, tc.failures[len(tc.failures)-1]) {
				t.Fatal(attempts, err)
			}
			var got int
			if err := Load(path, &got); err != nil || got != tc.want {
				t.Fatal(got, err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
				t.Fatal("temporary files left behind", entries, err)
			}
		})
	}
}
