package online

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// Adapted from zaiting-cloud/internal/online/qr.go. One identity can have one
// pending QR. Browser attempts never share the upstream key or cookie jar.
type qrLogin struct {
	attempt, key                  string
	jar                           http.CookieJar
	until                         time.Time
	polling, challenge, submitted bool
}

const (
	QRWaiting = "waiting"
	QRScanned = "scanned"
	QRExpired = "expired"
	QRVerify  = "verification"
	QRDone    = "done"
	webLogin  = "1"
)

var ErrNoQR = errors.New("本次扫码已结束，请重新获取二维码")

func temporaryLoginError(err error) bool {
	var ne net.Error
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		(errors.As(err, &ne) && ne.Timeout()) || errors.Is(err, httpError(502)) ||
		errors.Is(err, httpError(503)) || errors.Is(err, httpError(504))
}

func (n *Netease) StartQR(ctx context.Context) (string, error) {
	return n.StartAttempt(ctx, "")
}

func (n *Netease) StartAttempt(ctx context.Context, attempt string) (string, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return "", err
	}
	login := &qrLogin{attempt: attempt, jar: jar, until: time.Now().Add(2 * time.Minute)}
	n.mu.Lock()
	n.login = login
	n.mu.Unlock()
	var r struct {
		Code int
		Key  string `json:"unikey"`
	}
	_, err = n.postWithJar(ctx, "/api/login/qrcode/unikey", url.Values{"type": {webLogin}}, "", jar, &r)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.login != login {
		return "", ErrNoQR
	}
	if err != nil || ctx.Err() != nil || (r.Code != 0 && r.Code != 200) || r.Key == "" {
		n.login = nil
		if errors.Is(err, ErrLimited) {
			return "", ErrLimited
		}
		return "", errors.New("暂时无法获取网易云二维码，请稍后再试")
	}
	login.key = r.Key
	return "https://music.163.com/login?codekey=" + url.QueryEscape(r.Key), nil
}

func (n *Netease) CancelQR() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.login = nil
}

func (n *Netease) CancelAttempt(attempt string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.login != nil && n.login.attempt == attempt {
		n.login = nil
	}
}

func (n *Netease) QR(ctx context.Context) (string, error) {
	return n.PollAttempt(ctx, "", "")
}

// PollAttempt never publishes an incomplete login. Even a response carrying
// valid credentials must still belong to the same uncancelled scan.
func (n *Netease) PollAttempt(ctx context.Context, attempt, proof string) (string, error) {
	n.mu.Lock()
	login := n.login
	if login == nil || login.attempt != attempt || login.key == "" || login.polling {
		n.mu.Unlock()
		return "", ErrNoQR
	}
	if !time.Now().Before(login.until) {
		n.login = nil
		n.mu.Unlock()
		return QRExpired, nil
	}
	if proof != "" {
		if !login.challenge || login.submitted || strings.TrimSpace(proof) == "" || len(proof) > 4096 || strings.ContainsAny(proof, "\x00\r\n") {
			n.mu.Unlock()
			return "", errors.New("本次验证无效，请重新验证")
		}
		login.submitted = true
		login.challenge = false
	} else if login.challenge {
		n.mu.Unlock()
		return QRVerify, nil
	}
	login.polling = true
	n.mu.Unlock()

	ctx, cancel := context.WithDeadline(ctx, login.until)
	defer cancel()
	status, next, err := n.exchange(ctx, login, proof)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.login != login {
		return "", ErrNoQR
	}
	login.polling = false
	if ctx.Err() != nil {
		n.login = nil
		return "", ErrNoQR
	}
	if err != nil {
		n.login = nil
		return "", err
	}
	switch status {
	case QRWaiting, QRScanned:
		return status, nil
	case QRVerify:
		if !login.submitted {
			login.challenge = true
			return status, nil
		}
		n.login = nil
		return "", errors.New("网易云没有接受这次验证，请在网易云音乐 App 检查账号状态")
	case QRDone:
		previous := n.ses
		next.LinkedMS = max(previous.LinkedMS+1, time.Now().UnixMilli())
		n.ses = next
		if err := n.save(); err != nil {
			n.login = nil
			n.ses = previous
			return "", errors.New("无法保存网易云登录，请检查数据目录权限")
		}
		n.discovery = discoveryCache{}
	}
	n.login = nil
	return status, nil
}

func (n *Netease) exchange(ctx context.Context, login *qrLogin, proof string) (string, neteaseSession, error) {
	var empty neteaseSession
	form := url.Values{"key": {login.key}, "type": {webLogin}}
	if proof != "" {
		form.Set("secureCaptcha", proof)
	}
	var r struct{ Code int }
	got, err := n.postWithJar(ctx, "/api/login/qrcode/client/login", form, "", login.jar, &r)
	if errors.Is(err, ErrLimited) {
		return "", empty, ErrLimited
	}
	if err != nil {
		return "", empty, errors.New("暂时连不上网易云，请检查网络后重试")
	}
	switch r.Code {
	case 801:
		return QRWaiting, empty, nil
	case 802:
		return QRScanned, empty, nil
	case 800:
		return QRExpired, empty, nil
	case 8821:
		return QRVerify, empty, nil
	case 8830:
		return "", empty, errors.New("网易云需要进一步核实身份，请先在网易云音乐 App 查看安全提示，再回来扫码")
	case 803:
	default:
		return "", empty, errors.New("网易云未批准本次登录，请查看手机上的提示")
	}

	// Keep only cookies issued on confirmation. A repeated Set-Cookie can
	// revoke or overwrite earlier cookies with the same name.
	var auth, csrf string
	for _, c := range got {
		if c.MaxAge < 0 || (!c.Expires.IsZero() && !c.Expires.After(time.Now())) {
			c.Value = ""
		}
		switch c.Name {
		case "MUSIC_U":
			auth = c.Value
		case "__csrf":
			csrf = c.Value
		}
	}
	if auth == "" {
		return "", empty, errors.New("网易云没有返回有效登录信息，请稍后重试")
	}
	cookie := "MUSIC_U=" + auth
	if csrf != "" {
		cookie += "; __csrf=" + csrf
	}
	// Confirmation consumes a proof. Only the profile read may be retried.
	account, err := n.ask(ctx, cookie)
	if temporaryLoginError(err) && ctx.Err() == nil {
		select {
		case <-time.After(time.Second):
			account, err = n.ask(ctx, cookie)
		case <-ctx.Done():
			return "", empty, ctx.Err()
		}
	}
	if errors.Is(err, ErrLimited) {
		return "", empty, ErrLimited
	}
	if err != nil || !account.Linked {
		return "", empty, errors.New("扫码已确认，但暂时无法核实网易云账号，请稍后重试")
	}
	return QRDone, neteaseSession{Cookie: cookie, Name: account.Name, VIP: account.VIP}, nil
}
