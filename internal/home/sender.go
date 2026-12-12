package home

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"zaiting/internal/media"
	"zaiting/internal/store"
)

// Kept in the private volume, separate from the browser API and Compose.
// A failed connectivity check leaves an existing installation untouched.
type senderConfig struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

func ConfigureSender(dir, base string, in io.Reader) error {
	path := filepath.Join(dir, "miplay.json")
	if base == "off" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("无法移除全屋播放设置")
		}
		return nil
	}
	config, _, err := probeSender(base, in)
	if err != nil {
		return err
	}
	return store.Save(path, config)
}

// CheckSender performs discovery only. It does not open the home data volume
// or print device identifiers, IP addresses or the token.
func CheckSender(base string, in io.Reader) (int, error) {
	_, ids, err := probeSender(base, in)
	return len(ids), err
}

func probeSender(base string, in io.Reader) (senderConfig, []string, error) {
	secret, err := io.ReadAll(io.LimitReader(in, 1025))
	if err != nil || len(secret) > 1024 {
		return senderConfig{}, nil, errors.New("无法读取发送端密钥")
	}
	config := senderConfig{URL: base, Token: strings.TrimSpace(string(secret))}
	b, err := media.NewMiPlay(config.URL, config.Token)
	if err != nil {
		return senderConfig{}, nil, err
	}
	ids, err := senderDevices(b)
	return config, ids, err
}

func senderDevices(b *media.MiPlay) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	return b.Devices(ctx)
}

func boundDevices(dir string, ids []string) (int, error) {
	var ds []speaker
	if err := store.Load(filepath.Join(dir, "speakers.json"), &ds); err != nil {
		return 0, err
	}
	matched := make(map[string]bool)
	for _, d := range ds {
		if d.ID != "" && slices.Contains(ids, d.ID) {
			matched[d.ID] = true
		}
	}
	if len(matched) < 2 {
		return len(matched), errors.New("未同时发现两台已绑定且支持妙播的音箱")
	}
	return len(matched), nil
}

// CheckBoundSender uses only the installed sender and speaker settings.
// No accounts, music URLs or playback sessions are accessed.
func CheckBoundSender(dir string) (int, error) {
	b, err := LoadSender(dir)
	if err != nil || b == nil {
		return 0, errors.New("请检查已保存的妙播发送端设置")
	}
	ids, err := senderDevices(b)
	if err != nil {
		return 0, err
	}
	return boundDevices(dir, ids)
}

// InstallSender is for first-time setup. Publish a complete config only if
// the file does not already exist. Rollback requires the same private key.
func InstallSender(dir, base string, in io.Reader) error {
	path := filepath.Join(dir, "miplay.json")
	if base == "off" {
		var existing senderConfig
		if err := store.Load(path, &existing); err != nil {
			return err
		}
		secret, err := io.ReadAll(io.LimitReader(in, 1025))
		if err != nil || len(secret) > 1024 || existing.Token == "" || existing.Token != strings.TrimSpace(string(secret)) {
			return errors.New("保留其他发送端的设置")
		}
		return os.Remove(path)
	}
	config, ids, err := probeSender(base, in)
	if err != nil {
		return err
	}
	if _, err = boundDevices(dir, ids); err != nil {
		return err
	}
	if err = store.SaveNew(path, config); errors.Is(err, os.ErrExist) {
		return errors.New("已存在妙播发送端设置，保留原配置")
	}
	return err
}

// LoadSender never contacts the sender during normal service startup.
func LoadSender(dir string) (*media.MiPlay, error) {
	var config senderConfig
	if err := store.Load(filepath.Join(dir, "miplay.json"), &config); err != nil {
		return nil, err
	}
	if config == (senderConfig{}) {
		return nil, nil
	}
	return media.NewMiPlay(config.URL, config.Token)
}
