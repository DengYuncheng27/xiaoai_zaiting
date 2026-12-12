// Package store replaces small private JSON documents atomically.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	return publish(f.Name(), file)
}
