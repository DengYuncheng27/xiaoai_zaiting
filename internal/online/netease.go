package online

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Netease is 网易云音乐. Signed out it plays what is free in full; signed in, what the
// owner's own account may play in full. Trial clips are refused either way.
type Netease struct {
	Client *http.Client
	File   string // where the session is kept, 0600; empty: nowhere
	Base   string // endpoint override for tests

	mu        sync.Mutex
	ses       neteaseSession
	login     *qrLogin       // private to this identity and this scan
	discovery discoveryCache // session-scoped, never persisted
}

type neteaseSession struct {
	Cookie   string `json:"cookie"`
	Name     string `json:"name"`
	VIP      bool   `json:"vip"`
	LinkedMS int64  `json:"linked_ms"`
	Expired  bool   `json:"expired"`
}

// NeteaseAccount is what may be shown of the signed-in account.
// Account contains only the displayable status of a music login.
type NeteaseAccount = Account
type Account struct {
	Linked   bool   `json:"linked"`
	Name     string `json:"name,omitempty"`
	VIP      bool   `json:"vip"`
	LinkedMS int64  `json:"linked_ms,omitempty"`
	Expired  bool   `json:"expired"`
}

// Name implements Source.
func (*Netease) Name() string { return "netease" }

// Load reads the kept session.
func (n *Netease) Load() error {
	b, err := os.ReadFile(n.File)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return json.Unmarshal(b, &n.ses)
}

// save is called with mu held.
func (n *Netease) save() error {
	if n.File == "" {
		return nil
	}
	if n.ses.Cookie == "" {
		if err := os.Remove(n.File); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.Marshal(n.ses)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(n.File), 0o700); err != nil {
		return err
	}
	tmp := n.File + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, n.File)
}

// Account tells who is signed in.
func (n *Netease) Account() NeteaseAccount {
	n.mu.Lock()
	defer n.mu.Unlock()
	s := n.ses
	return NeteaseAccount{Linked: s.Cookie != "", Name: s.Name, VIP: s.VIP, LinkedMS: s.LinkedMS, Expired: s.Expired}
}

func (n *Netease) cookie() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ses.Expired {
		return ""
	}
	return n.ses.Cookie
}

func (n *Netease) post(ctx context.Context, path string, form url.Values, cookie string, v any) ([]*http.Cookie, error) {
	return n.postWithJar(ctx, path, form, cookie, nil, v)
}

func (n *Netease) postWithJar(ctx context.Context, path string, form url.Values, cookie string, jar http.CookieJar, v any) ([]*http.Cookie, error) {
	base := n.Base
	if base == "" {
		base = "https://music.163.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://music.163.com/")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	// The cookie goes nowhere else, and never over plain HTTP.
	client := *n.Client
	client.Jar = jar
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, ErrLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, httpError(resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var code struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(b, &code); err != nil {
		return nil, err
	}
	if code.Code == 405 || code.Code == -460 || code.Code == -462 {
		return nil, ErrLimited
	}
	return resp.Cookies(), json.Unmarshal(b, v)
}

// Search implements Source. Its answer says what the account at hand may play.
func (n *Netease) Search(ctx context.Context, q string) ([]Candidate, error) {
	var r struct {
		Result struct {
			Songs []struct {
				ID int64 `json:"id"`
				N  text  `json:"name"`
				Dt int64 `json:"dt"`
				Ar []struct {
					Name string `json:"name"`
				} `json:"ar"`
				Fee int `json:"fee"`
				Al  struct {
					Name text   `json:"name"`
					Pic  string `json:"picUrl"`
				} `json:"al"`
				P struct {
					Pl int64 `json:"pl"`
					St int   `json:"st"`
				} `json:"privilege"`
			} `json:"songs"`
		} `json:"result"`
	}
	pn, size := 1, 30
	form := url.Values{"s": {q}, "type": {"1"}, "limit": {strconv.Itoa(size)}, "offset": {strconv.Itoa((pn - 1) * size)}}
	if _, err := n.post(ctx, "/api/cloudsearch/pc", form, n.cookie(), &r); err != nil {
		return nil, err
	}
	var out []Candidate
	for _, s := range r.Result.Songs {
		var as []string
		for _, a := range s.Ar {
			as = append(as, a.Name)
		}
		c := Candidate{Source: "netease", ID: strconv.FormatInt(s.ID, 10), Title: unesc(s.N), Artist: strings.Join(as, "/"),
			DurationMS: s.Dt, Restricted: s.P.Pl <= 0 || s.P.St < 0}
		c.Member = s.Fee != 0 && s.Fee != 8
		c.Album = unesc(s.Al.Name)
		if s.Al.Pic != "" {
			c.Cover = CoverID(s.Al.Pic + "?param=500y500")
		}
		out = append(out, c)
	}
	return out, nil
}

const (
	neteaseURL    = "/api/song/enhance/player/url/v1"
	neteaseOldURL = "/api/song/enhance/player/url"
)

// Resolve implements Source. A browser's session alone gets addresses that the CDN answers
// with 403 and a web page; as the desktop client's the same session gets good ones.
func (n *Netease) Resolve(ctx context.Context, c Candidate) (string, error) {
	cookie := n.cookie()
	if cookie != "" {
		cookie += "; os=pc"
	}
	u, err := n.songURL(ctx, neteaseURL, cookie, c)
	if errors.Is(err, ErrNoAudio) {
		if u, err := n.songURL(ctx, neteaseOldURL, cookie, c); err == nil {
			return u, nil
		}
	}
	return u, err
}

// ResolveFree asks as somebody who is not signed in: what everybody may hear needs no session.
func (n *Netease) ResolveFree(ctx context.Context, c Candidate) (string, error) {
	if n.cookie() == "" {
		return "", ErrNoAudio
	}
	return n.songURL(ctx, neteaseURL, "", c)
}

func (n *Netease) songURL(ctx context.Context, path, cookie string, c Candidate) (string, error) {
	var r struct {
		Data []struct {
			URL   string          `json:"url"`
			Code  int             `json:"code"`
			Type  string          `json:"type"`
			Trial json.RawMessage `json:"freeTrialInfo"`
		} `json:"data"`
	}
	level, br := "exhigh", "320000"
	form := url.Values{"ids": {"[" + c.ID + "]"}, "level": {level}, "encodeType": {"mp3"}, "br": {br}}
	if _, err := n.post(ctx, path, form, cookie, &r); err != nil {
		return "", err
	}
	if len(r.Data) == 0 {
		return "", fmt.Errorf("%w（没有数据）", ErrNoAudio)
	}
	d := r.Data[0]
	switch {
	case len(d.Trial) > 0 && string(d.Trial) != "null":
		return "", ErrTrial
	case d.URL == "" && d.Code == 404:
		return "", fmt.Errorf("%w（代码 404）", ErrNoAudio)
	case d.URL == "":
		return "", fmt.Errorf("%w（代码 %d）", ErrRestricted, d.Code)
	case d.Type != "" && !strings.EqualFold(d.Type, "mp3"):
		return "", fmt.Errorf("%w（格式 %.8q）", ErrNoAudio, d.Type)
	}
	return d.URL, nil
}

func (n *Netease) ask(ctx context.Context, cookie string) (NeteaseAccount, error) {
	var r struct {
		Code    int `json:"code"`
		Profile *struct {
			Name string `json:"nickname"`
			VIP  int    `json:"vipType"`
		} `json:"profile"`
	}
	if _, err := n.post(ctx, "/api/nuser/account/get", url.Values{}, cookie, &r); err != nil {
		return NeteaseAccount{}, err
	}
	if r.Code != 200 && r.Code != 301 && r.Code != 401 {
		return NeteaseAccount{}, errors.New("网易云返回了看不懂的内容")
	}
	if r.Code != 200 || r.Profile == nil {
		return NeteaseAccount{}, nil
	}
	return NeteaseAccount{Linked: true, Name: r.Profile.Name, VIP: r.Profile.VIP > 0}, nil
}

// Check asks whether the session still holds, and for whom.
func (n *Netease) Check(ctx context.Context) error {
	n.mu.Lock()
	cookie := n.ses.Cookie
	n.mu.Unlock()
	if cookie == "" {
		return nil
	}
	a, err := n.ask(ctx, cookie)
	if err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ses.Cookie != cookie {
		return nil
	}
	n.ses.Expired = !a.Linked
	if a.Linked {
		n.ses.Name, n.ses.VIP = a.Name, a.VIP
	}
	return n.save()
}

// Run checks the session now and twice a day.
func (n *Netease) Run(ctx context.Context) {
	for {
		c, cancel := context.WithTimeout(ctx, 15*time.Second)
		n.Check(c) // offline: as before
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(12 * time.Hour):
		}
	}
}

// Logout unlinks only this service. A login imported from another local
// player may still be in use there. Do not revoke it across applications.
func (n *Netease) Logout(_ context.Context) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	previous := n.ses
	n.discovery = discoveryCache{}
	n.ses, n.login = neteaseSession{}, nil
	if err := n.save(); err != nil {
		n.ses = previous
		return errors.New("移除本地登录失败")
	}
	return nil
}
