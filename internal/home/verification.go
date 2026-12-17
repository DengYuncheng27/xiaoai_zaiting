package home

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"zaiting/internal/online"
)

// Adapted from zaiting-cloud/internal/studio/verification.go. The SDK
// needs browser storage, so keep it on a separate origin with no API.
//
//go:embed verification.html
var verificationPage string

// StartVerification must run before the app starts serving requests. Docker
// exposes only 18564 alongside the standard player port. Other instances
// (including tests) use an ephemeral port on the same listening interface.
func (a *App) StartVerification(ctx context.Context, address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	origin, err := url.Parse(a.cfg.Origin)
	if err != nil || origin.Scheme != "http" || !regexp.MustCompile(`^[a-zA-Z0-9.\[\]:_-]+$`).MatchString(a.host) {
		return errors.New("仅支持内网 HTTP 地址")
	}
	verifyPort := "0"
	if port == "18562" {
		verifyPort = "18564"
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, verifyPort))
	if err != nil {
		return err
	}
	a.verifyHost = net.JoinHostPort(origin.Hostname(), strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
	if a.verifyHost == a.host {
		a.verifyHost = ""
		ln.Close()
		return errors.New("请将验证页和播放器的端口分开")
	}
	srv := http.Server{Handler: http.HandlerFunc(a.serveVerification), ReadHeaderTimeout: 4 * time.Second,
		ReadTimeout: 8 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second,
		MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Print("网易云验证页面已停止")
		}
	}()
	return nil
}

func (a *App) verificationPolicy(w http.ResponseWriter) {
	if a.verifyHost != "" {
		const csp = "Content-Security-Policy"
		w.Header().Set(csp, w.Header().Get(csp)+"; frame-src 'self' http://"+a.verifyHost)
	}
}

func (a *App) musicLoginStatus(state string) object {
	res := object{"state": state}
	if state == online.QRVerify && a.verifyHost != "" {
		res["verification"] = "http://" + a.verifyHost
	}
	return res
}

func (a *App) serveVerification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Permissions-Policy", "microphone=(), camera=(), geolocation=()")
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !local(ip) || !strings.EqualFold(r.Host, a.verifyHost) || r.URL.RawQuery != "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.URL.Path != "/music-verification" || r.Method != "GET" && r.Method != "HEAD" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cross-Origin-Resource-Policy", "same-site")
	nonce := rand.Text()
	const static = "https://cstaticdun.126.net https://cstaticdun1.126.net https://acstatic-dun.126.net"
	const api = "https://c.dun.163.com https://c.dun.163yun.com https://c-v6.dun.163.com https://ac.dun.163.com https://ac.dun.163yun.com https://ac-v6.dun.163yun.com https://da.dun.163.com"
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox allow-scripts allow-same-origin; frame-ancestors http://"+a.host+"; form-action 'none'; base-uri 'none'; "+
		// The vendor widget compiles its own UI templates at runtime. Keep
		// that permission off the player, which never loads vendor JS.
		"script-src 'unsafe-eval' 'nonce-"+nonce+"' "+static+" "+api+" https://*.nstool.netease.com; "+
		"style-src 'unsafe-inline' "+static+"; img-src data: "+static+" "+api+" https://necaptcha.nosdn.127.net https://necaptcha1.nosdn.127.net https://nos.netease.com; "+
		"connect-src "+api+" "+static+" https://fp-upload.dun.163.com https://ir-sdk.dun.163.com https://ir-sdk.dun.163yun.com; frame-src "+api)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method != "HEAD" {
		_, _ = io.WriteString(w, strings.NewReplacer("__NONCE__", nonce, "__PLAYER__", a.host).Replace(verificationPage))
	}
}
