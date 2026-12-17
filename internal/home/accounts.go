package home

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
	"zaiting/internal/auth"
	"zaiting/internal/online"
	"zaiting/internal/store"
)

const cookieName = "zt_session"
const guestID = "guest" // Reserved actor for shared speaker history, never a login.

type profile struct {
	listenerID string // request-scoped music selection, never trusted for privileges
	ID         string `json:"id"`
	Name       string `json:"name"`
	Admin      bool   `json:"admin"`
}
type member struct {
	profile
	Hash []byte
	Salt []byte
	Cost int
}
type login struct {
	Key, Member string
	Until       time.Time
}
type records struct {
	People      []member
	Sessions    []login
	GuestAccess bool
}
type accounts struct {
	sync.RWMutex
	records
	code string
	dir  string
	// Reuse the original login for the default music identity.
	music   *online.Netease
	limiter *auth.Limiter
}

func (a *accounts) open(root string, demo bool) error {
	a.dir = root
	a.music = &online.Netease{Client: &http.Client{Timeout: 10 * time.Second}}
	a.limiter = auth.NewLimiter()
	if demo {
		a.People = []member{{profile: profile{ID: "demo", Name: "体验成员", Admin: true}}}
		return nil
	}
	if err := store.Load(filepath.Join(root, "members.json"), &a.records); err != nil {
		return err
	}
	if len(a.People) == 0 {
		c, err := auth.LoadOrCreateSetupCode(filepath.Join(root, "setup.txt"))
		a.code = c
		return err
	}
	for _, p := range a.People {
		if p.ID == "" || p.ID == guestID || len(p.Hash) != 32 || len(p.Salt) < 16 || p.Cost < 10000 {
			return errors.New("成员文件损坏，已停止启动")
		}
	}
	admin := a.adminID()
	if admin == "" {
		return errors.New("未找到家庭管理员")
	}
	// Reuse the administrator's existing session in place. Old personal
	// files are never loaded, rewritten or used as a fallback.
	a.music.File = filepath.Join(root, "cloud-"+admin+".json")
	return a.music.Load()
}
func (a *accounts) adminID() string {
	a.RLock()
	defer a.RUnlock()
	for _, p := range a.People {
		if p.Admin {
			return p.ID
		}
	}
	return ""
}
func (a *accounts) profiles() []profile {
	a.RLock()
	defer a.RUnlock()
	var ps []profile
	for _, m := range a.People {
		ps = append(ps, m.profile)
	}
	return ps
}
func (a *accounts) first() bool { a.RLock(); defer a.RUnlock(); return len(a.People) == 0 }
func (a *accounts) guestsAllowed() bool {
	a.RLock()
	defer a.RUnlock()
	return len(a.People) > 0 && a.GuestAccess
}
func (a *accounts) setGuestAccess(enabled bool) error {
	a.Lock()
	defer a.Unlock()
	next := a.records
	next.GuestAccess = enabled
	return a.save(next)
}
func (a *accounts) save(next records) error {
	if store.Save(filepath.Join(a.dir, "members.json"), next) != nil {
		return errors.New("无法保存成员，请检查数据目录权限")
	}
	a.records = next
	return nil
}

type keys struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Setup    string `json:"setup"`
	ID       string `json:"id"`
}

var errDenied = errors.New("登录信息不正确，请重新输入")

func (a *accounts) alter(k keys, first bool) (profile, error) {
	k.Name = strings.TrimSpace(k.Name)
	if k.Name == "" || utf8.RuneCountInString(k.Name) > 24 || strings.IndexFunc(k.Name, unicode.IsControl) >= 0 {
		return profile{}, errors.New("请输入 1 至 24 个字的成员名")
	}
	if len(k.Password) > 256 || utf8.RuneCountInString(k.Password) < 8 {
		return profile{}, errors.New("密码需要 8 位以上，最长 256 字节")
	}
	a.Lock()
	defer a.Unlock()
	if first != (len(a.People) == 0) || (first && (!auth.SetupCodeMatches(a.code, k.Setup) || k.ID != "")) {
		return profile{}, errDenied
	}
	next := a.records
	next.People = slices.Clone(a.People)
	next.Sessions = slices.Clone(a.Sessions)
	if first {
		next.GuestAccess = false
	}
	for _, m := range next.People {
		if strings.EqualFold(m.Name, k.Name) && m.ID != k.ID {
			return profile{}, errors.New("已经有同名成员")
		}
	}
	h, s, err := auth.Hash(k.Password)
	if err != nil {
		return profile{}, err
	}
	p := profile{ID: k.ID, Name: k.Name, Admin: first}
	if k.ID != "" {
		i := slices.IndexFunc(next.People, func(m member) bool { return m.ID == k.ID })
		if i < 0 {
			return profile{}, errDenied
		}
		p.Admin = next.People[i].Admin
		next.People[i] = member{p, h, s, auth.Iterations}
		next.Sessions = slices.DeleteFunc(next.Sessions, func(l login) bool { return l.Member == p.ID })
	} else {
		if len(next.People) >= 24 {
			return profile{}, errors.New("家庭成员已满")
		}
		p.ID = auth.NewToken()[:16]
		next.People = append(next.People, member{p, h, s, auth.Iterations})
	}
	if err := a.save(next); err != nil {
		return profile{}, err
	}
	if first {
		a.code = ""
		_ = os.Remove(filepath.Join(a.dir, "setup.txt"))
		a.music.File = filepath.Join(a.dir, "cloud-"+p.ID+".json")
	}
	return p, nil
}
func digest(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func (a *accounts) signin(k keys, ip string) (string, error) {
	if ok, _ := a.limiter.Allow(ip, time.Now()); !ok {
		return "", errors.New("尝试过于频繁，稍后再试")
	}
	if a.first() {
		if _, err := a.alter(k, true); err != nil {
			a.limiter.Fail(ip, time.Now())
			return "", err
		}
	}
	a.Lock()
	defer a.Unlock()
	m := a.People[0] // verify even an unknown name
	for _, p := range a.People {
		if strings.EqualFold(p.Name, strings.TrimSpace(k.Name)) {
			m = p
			break
		}
	}
	if len(k.Password) > 256 || !auth.Verify(k.Password, m.Hash, m.Salt, m.Cost) || !strings.EqualFold(m.Name, strings.TrimSpace(k.Name)) {
		a.limiter.Fail(ip, time.Now())
		return "", errDenied
	}
	a.limiter.Reset(ip)
	token := auth.NewToken()
	next := a.records
	next.Sessions = nil
	for _, l := range a.Sessions {
		if time.Now().Before(l.Until) {
			next.Sessions = append(next.Sessions, l)
		}
	}
	next.Sessions = append(next.Sessions, login{digest(token), m.ID, time.Now().Add(30 * 24 * time.Hour)})
	next.Sessions = next.Sessions[max(0, len(next.Sessions)-100):]
	return token, a.save(next)
}
func (a *accounts) who(token string) profile {
	if token == "" {
		return profile{}
	}
	key := digest(token)
	a.RLock()
	defer a.RUnlock()
	for _, l := range a.Sessions {
		if l.Key == key && time.Now().Before(l.Until) {
			for _, p := range a.People {
				if p.ID == l.Member {
					return p.profile
				}
			}
		}
	}
	return profile{}
}
func (a *accounts) out(token string) error {
	a.Lock()
	defer a.Unlock()
	key := digest(token)
	next := a.records
	next.Sessions = slices.DeleteFunc(slices.Clone(a.Sessions), func(l login) bool { return l.Key == key })
	return a.save(next)
}
