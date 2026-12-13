// Package store replaces small private JSON documents atomically.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

func Load(file string, v any) error {
	if file == "" {
		return nil
	}
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("读取 %s 失败，保留原文件: %w", filepath.Base(file), err)
	}
	return nil
}
func Save(file string, v any) error {
	return save(file, v, os.Rename)
}

// SaveNew atomically publishes a new document, never replacing a file owned
// by an earlier installation. Both paths are on the same private volume.
func SaveNew(file string, v any) error {
	return save(file, v, os.Link)
}

func save(file string, v any, publish func(string, string) error) error {
	if file == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".save-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(v)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	err = publish(f.Name(), file)
	if runtime.GOOS == "windows" {
		// A reader without delete sharing can briefly block replacement
		// of room.json during pause. Retry the same synced file for up to
		// 155 ms. Never remove the old state or turn a link into a rename.
		const sharingViolation = syscall.Errno(32)
		for delay := 5 * time.Millisecond; delay <= 80*time.Millisecond; delay *= 2 {
			if !errors.Is(err, os.ErrPermission) && !errors.Is(err, sharingViolation) {
				break
			}
			time.Sleep(delay)
			err = publish(f.Name(), file)
		}
	}
	return err
}
