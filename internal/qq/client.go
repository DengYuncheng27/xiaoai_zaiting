// Package qq adapts the private qq-music-api companion. Only an opaque
// household session identifier is held here. QQ credentials stay in the
// companion's encrypted store. Never forward arbitrary routes or cookies.
package qq

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"zaiting/internal/online"
	"zaiting/internal/store"
)

var (
	ErrOffline = errors.New("未能连接 QQ 音乐服务，请检查本机的 QQ 音乐组件")
	ErrRequest = errors.New("QQ 音乐暂时无法完成请求，请稍后重试")
	ErrLogin   = errors.New("QQ 音乐登录已失效，请管理员重新扫码")
	errSave    = errors.New("QQ 音乐登录状态保存失败，请检查数据目录权限")
)

type session struct {
	Token  string         `json:"token"`
	Status online.Account `json:"status"`
}
type Client struct {
	addr, file string
	http       *http.Client
	readOnly   bool
	mu         sync.Mutex
	saved      session
	pending    string
	generation uint64
	cursors    map[cursorKey]string
	poll       sync.Mutex
}

// The Docker service is on a private project network. A native development
// process may instead explicitly point to a loopback port.
func Open(dir, endpoint string) (*Client, error) {
	if endpoint == "" {
		endpoint = "http://127.0.0.1:3200"
		if _, err := os.Stat("/.dockerenv"); err == nil {
			endpoint = "http://zaiting-qq:3200"
		}
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" || u.Hostname() == "" || u.Port() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || (u.Hostname() != "zaiting-qq" && !net.ParseIP(u.Hostname()).IsLoopback()) {
		return nil, errors.New("QQ 音乐服务地址只支持本机回环端口或容器内部服务名")
	}
	client := &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{
		DialContext: dialPrivate, IdleConnTimeout: 60 * time.Second, MaxIdleConnsPerHost: 5,
	}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	c := &Client{addr: endpoint, http: client}
	if dir != "" {
		c.file = filepath.Join(dir, "qq-session.json")
		if store.Load(c.file, &c.saved) != nil {
			return nil, errors.New("无法读取 QQ 音乐登录状态")
		}
	}
	return c, nil
}

// OpenReadOnly makes a separate, non-persisting client for the CLI check.
func OpenReadOnly(dir, endpoint string) (*Client, error) {
	c, err := Open(dir, endpoint)
	if err != nil {
		return nil, err
	}
	c.file = ""
	c.readOnly = true
	return c, nil
}

func dialPrivate(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, ErrOffline
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, ErrOffline
	}
	d := net.Dialer{Timeout: 3 * time.Second}
	for _, a := range addresses {
		if !a.IP.IsPrivate() && !a.IP.IsLoopback() {
			continue
		}
		if conn, err := d.DialContext(ctx, network, net.JoinHostPort(a.IP.String(), port)); err == nil {
			return conn, nil
		}
	}
	return nil, ErrOffline
}
func (*Client) Name() string  { return "qq" }
func (*Client) Label() string { return "QQ 音乐" }
func (c *Client) Account() online.Account {
	c.mu.Lock()
	defer c.mu.Unlock()
	a := c.saved.Status
	a.Linked = c.saved.Token != ""
	return a
}
func (c *Client) token() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.saved.Status.Expired {
		return ""
	}
	return c.saved.Token
}

const bodyLimit = 16 << 20

func (c *Client) get(ctx context.Context, path string, args url.Values, token string, dest any) error {
	endpoint := c.addr + path
	if len(args) > 0 {
		endpoint += "?" + args.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return ErrRequest
	}
	return c.do(req, token, dest)
}

func (c *Client) do(req *http.Request, token string, dest any) error {
	req.Header.Set("X-Zaiting-QQ", "1")
	if token != "" {
		req.Header.Set("X-QQ-Session", token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return req.Context().Err()
		}
		return ErrOffline
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		c.mu.Lock()
		if token != "" && token == c.saved.Token && !c.saved.Status.Expired {
			c.saved.Status.Expired = true
			_ = store.Save(c.file, c.saved)
		}
		c.mu.Unlock()
		return ErrLogin
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return ErrRequest
	}
	if dest == nil {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, bodyLimit+1))
	if err != nil || len(b) > bodyLimit || json.Unmarshal(b, dest) != nil {
		return ErrRequest
	}
	return nil
}

func (c *Client) private(ctx context.Context, path string, q url.Values, dest any) error {
	t := c.token()
	if t == "" {
		return ErrLogin
	}
	err := c.get(ctx, path, q, t, dest)
	if err == nil && c.token() != t {
		return ErrLogin
	}
	return err
}

func (c *Client) cancel(ctx context.Context, key string) {
	if key == "" {
		return
	}
	ctx, done := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer done()
	_ = c.get(ctx, "/login/qr/cancel", url.Values{"key": {key}}, "", nil)
}
func (c *Client) Cancel(ctx context.Context) {
	c.mu.Lock()
	pending := c.pending
	c.pending = ""
	c.generation++
	c.mu.Unlock()
	c.cancel(ctx, pending)
}
func (c *Client) Start(ctx context.Context) ([]byte, error) {
	c.mu.Lock()
	prev := c.pending
	c.pending = ""
	c.generation++
	version := c.generation
	c.mu.Unlock()
	c.cancel(ctx, prev)
	var key struct{ Data struct{ Unikey string } }
	if err := c.get(ctx, "/login/qr/key", url.Values{"channel": {"qqmusic"}}, "", &key); err != nil {
		return nil, err
	}
	if key.Data.Unikey == "" {
		return nil, ErrRequest
	}
	claimed := false
	defer func() {
		if !claimed {
			c.cancel(ctx, key.Data.Unikey)
		}
	}()
	var qr struct{ Data struct{ QRImg string } }
	if err := c.get(ctx, "/login/qr/create", url.Values{"key": {key.Data.Unikey}}, "", &qr); err != nil {
		return nil, err
	}
	_, data, ok := strings.Cut(qr.Data.QRImg, ";base64,")
	body, err := base64.StdEncoding.DecodeString(data)
	typ := http.DetectContentType(body)
	if !ok || err != nil || len(body) > 512<<10 || typ != "image/png" && typ != "image/jpeg" && typ != "image/gif" {
		return nil, ErrRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if version != c.generation || ctx.Err() != nil {
		return nil, online.ErrNoQR
	}
	c.pending = key.Data.Unikey
	claimed = true
	return body, nil
}
func (c *Client) forget(ctx context.Context, t string) {
	if t == "" {
		return
	}
	ctx, done := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer done()
	_ = c.get(ctx, "/logout", nil, t, nil)
}
func (c *Client) QR(ctx context.Context) (string, error) {
	c.poll.Lock()
	defer c.poll.Unlock()
	c.mu.Lock()
	key, version := c.pending, c.generation
	c.mu.Unlock()
	if key == "" {
		return "", online.ErrNoQR
	}
	var answer struct {
		Code                                     int
		Cookie                                   string
		Message, FailureReason, UpstreamErrorKey string
		UpstreamCode                             int
	}
	if err := c.get(ctx, "/login/qr/check", url.Values{"key": {key}}, "", &answer); err != nil {
		return "", err
	}
	switch answer.Code {
	case 801:
		return online.QRWaiting, nil
	case 802:
		return online.QRScanned, nil
	case 800:
		c.mu.Lock()
		if version == c.generation {
			c.pending = ""
		}
		c.mu.Unlock()
		if answer.UpstreamCode == 20279 || answer.UpstreamErrorKey == "auth.device-limit" {
			return "", errors.New("QQ 音乐登录设备数已达上限，请在 App 的登录设备管理中检查后再试")
		}
		if answer.FailureReason == "login-rejected" {
			return "", errors.New("QQ 音乐未同意登录，请用 QQ 音乐 App 重新扫码并确认")
		}
		if answer.Message == "QR login failed" {
			return "", errors.New("QQ 音乐扫码登录失败，请检查网络后重新扫码")
		}
		return online.QRExpired, nil
	case 803:
	default:
		return "", ErrRequest
	}
	t, ok := strings.CutPrefix(answer.Cookie, "qqmusic_session=")
	if !ok || t == "" || len(t) > 512 || strings.ContainsAny(t, ";\r\n ") {
		return "", ErrRequest
	}
	var status struct {
		Data struct {
			Profile *struct {
				Nickname, Nick string
				Info           struct{ Nickname, Nick string }
			}
		}
	}
	if err := c.get(ctx, "/login/status", nil, t, &status); err != nil {
		return "", err
	}
	profile := status.Data.Profile
	if profile == nil {
		return "", ErrLogin
	}
	next := session{Token: t, Status: online.Account{Linked: true, Name: pick(profile.Nickname, profile.Nick, profile.Info.Nickname, profile.Info.Nick), LinkedMS: time.Now().UnixMilli()}}
	var vip struct {
		IsVip    bool
		VIPLevel string
	}
	probe, stop := context.WithTimeout(ctx, 2400*time.Millisecond)
	if c.get(probe, "/user/vip", nil, t, &vip) == nil {
		next.Status.VIP = vip.IsVip || vip.VIPLevel == "super" || vip.VIPLevel == "green"
	}
	stop()
	c.mu.Lock()
	if version != c.generation || key != c.pending || ctx.Err() != nil {
		current := c.saved.Token
		c.mu.Unlock()
		if t != current {
			c.forget(ctx, t)
		}
		return "", online.ErrNoQR
	}
	old := c.saved.Token
	if store.Save(c.file, next) != nil {
		c.mu.Unlock()
		if old != t {
			c.forget(ctx, t)
		}
		return "", errSave
	}
	c.saved = next
	c.pending = ""
	c.generation++
	c.mu.Unlock()
	if old != t {
		c.forget(ctx, old)
	}
	return online.QRDone, nil
}
func (c *Client) Logout(ctx context.Context) error {
	c.mu.Lock()
	pending, t := c.pending, c.saved.Token
	if store.Save(c.file, session{}) != nil {
		c.mu.Unlock()
		return errSave
	}
	c.saved = session{}
	c.pending = ""
	c.generation++
	c.mu.Unlock()
	c.cancel(ctx, pending)
	c.forget(ctx, t)
	return nil
}
