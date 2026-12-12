// Package output connects explicitly paired audio renderers to the home
// server. The renderer dials out. No LAN listening socket, browser cookie,
// music account, file name or executable path is shared with the peer.
package output

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	protocol  = "zaiting-output/1"
	Path      = "/api/output/"
	MaxBytes  = 32 << 20
	MaxFrames = 1800 * 48000
)

var (
	validID     = regexp.MustCompile(`^out-[a-z0-9-]{1,32}$`)
	ErrPair     = errors.New("请检查电脑扬声器的配对设置")
	ErrOffline  = errors.New("电脑扬声器暂时离线，请确认电脑已登录、音响已接好")
	ErrPlayback = errors.New("电脑扬声器未能准备音频，请检查输出设备和 FFmpeg")
)

// Derive distinct, pinned client and server identities from each output's
// own random pairing secret. Only the public output ID precedes mutual TLS.
// A renderer cannot authenticate for a different output or act as a user.
func credentials(id, secret string, server bool) (*tls.Config, error) {
	seed, err := hex.DecodeString(secret)
	if !validID.MatchString(id) || err != nil || len(seed) != 32 {
		return nil, ErrPair
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true}
	for _, host := range []bool{true, false} {
		role, usage := "renderer", x509.ExtKeyUsageClientAuth
		if host {
			role, usage = "host", x509.ExtKeyUsageServerAuth
		}
		key, err := hkdf.Key(sha256.New, seed, nil, protocol+"/"+id+"/"+role, ed25519.SeedSize)
		if err != nil {
			return nil, err
		}
		private := ed25519.NewKeyFromSeed(key)
		name := role + "." + id + ".invalid"
		t := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Unix(0, 0), NotAfter: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC),
			DNSNames: []string{name}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage}}
		der, err := x509.CreateCertificate(rand.Reader, t, t, private.Public(), private)
		if err != nil {
			return nil, err
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, err
		}
		if host == server {
			cfg.Certificates = []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: private, Leaf: cert}}
		} else {
			roots := x509.NewCertPool()
			roots.AddCert(cert)
			if server {
				cfg.ClientAuth = tls.RequireAndVerifyClientCert
				cfg.ClientCAs = roots
			} else {
				cfg.ServerName = name
				cfg.RootCAs = roots
			}
		}
	}
	return cfg, nil
}

// Cells are newline-delimited JSON smaller than the fixed read buffer. Only
// a load command can carry a payload, exactly Bytes bytes of MP3 after it.
type Command struct {
	Op    string `json:"op"`
	Bytes int    `json:"bytes,omitempty"`
	Level int    `json:"level"`
	Epoch int64  `json:"epoch,omitempty"`
}
type Reply struct {
	OK     bool  `json:"ok"`
	Frames int64 `json:"frames,omitempty"`
	Time   int64 `json:"time,omitempty"`
	Error  int64 `json:"error,omitempty"`
	Jumps  int   `json:"jumps,omitempty"`
	XRuns  int   `json:"xruns,omitempty"`
}
type channel struct {
	net.Conn
	r *bufio.Reader
	w *json.Encoder
}

func openChannel(ctx context.Context, c *tls.Conn) (*channel, error) {
	if err := c.HandshakeContext(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return &channel{c, bufio.NewReader(c), json.NewEncoder(c)}, nil
}
func (c *channel) receive(v any) error {
	b, err := c.r.ReadSlice('\n')
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// The upgrade reuses the app's existing private LAN address and Host check.
// There is no unauthenticated fallback or redirect.
func dial(ctx context.Context, addr, host, id string, config *tls.Config) (*channel, error) {
	c, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(6 * time.Second))
	req, err := http.NewRequest(http.MethodGet, "http://"+host+Path+id, nil)
	if err != nil || req.URL.Host != host || req.URL.User != nil {
		c.Close()
		return nil, ErrPair
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", protocol)
	if err = req.Write(c); err != nil {
		c.Close()
		return nil, err
	}
	reader := bufio.NewReader(c)
	rsp, err := http.ReadResponse(reader, req)
	if err != nil || rsp.StatusCode != http.StatusSwitchingProtocols || rsp.Header.Get("Upgrade") != protocol || reader.Buffered() != 0 {
		c.Close()
		return nil, ErrPair
	}
	return openChannel(ctx, tls.Client(c, config))
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, sub, extended := strings.Cut(strings.TrimPrefix(r.URL.Path, Path), "/")
	d := h.get(id)
	if d == nil || d.config == nil || extended && sub != "endpoint" || r.Method != "GET" || r.Header.Get("Origin") != "" || r.Header.Get("Upgrade") != protocol ||
		!strings.EqualFold(r.Header.Get("Connection"), "upgrade") || r.ContentLength != 0 || r.URL.RawQuery != "" {
		http.NotFound(w, r)
		return
	}
	raw, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(5 * time.Second))
	if buf.Reader.Buffered() != 0 {
		return
	}
	if _, err = fmt.Fprintf(raw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\n", protocol); err != nil {
		return
	}
	c, err := openChannel(r.Context(), tls.Server(raw, d.config))
	if err != nil {
		return
	}
	defer c.Close()
	if extended {
		var ep Endpoint
		if c.receive(&ep) != nil {
			return
		}
		d = h.register(id, ep)
		if d == nil {
			return
		}
	} else if !h.legacy(id) {
		return
	}
	d.serve(c)
}

// Renderer is implemented by the native helper on the output computer.
// Any error ends the lease. Lost connections always silence the old player.
type Renderer interface {
	Execute(context.Context, Command, io.Reader) (Reply, error)
	Close()
}

func Receive(ctx context.Context, addr, host, id, secret string, renderer Renderer) error {
	return ReceiveEndpoint(ctx, addr, host, id, secret, nil, renderer)
}

func ReceiveEndpoint(ctx context.Context, addr, host, id, secret string, ep *Endpoint, renderer Renderer) error {
	config, err := credentials(id, secret, false)
	if err != nil {
		return err
	}
	path := id
	if ep != nil {
		path += "/endpoint"
	}
	c, err := dial(ctx, addr, host, path, config)
	if err != nil {
		return err
	}
	defer c.Close()
	defer renderer.Close()
	if ep != nil {
		if err := c.w.Encode(ep); err != nil {
			return err
		}
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	for {
		_ = c.SetDeadline(time.Now().Add(8 * time.Second))
		var q Command
		if err = c.receive(&q); err != nil {
			return err
		}
		if q.Level < 0 || q.Level > 100 || q.Bytes < 0 || q.Bytes > MaxBytes || (q.Op == "load") != (q.Bytes > 0) {
			return ErrPair
		}
		if q.Op == "load" {
			_ = c.SetDeadline(time.Now().Add(18 * time.Second))
		}
		data := &io.LimitedReader{R: c.r, N: int64(q.Bytes)}
		reply, err := renderer.Execute(ctx, q, data)
		if err != nil || data.N != 0 {
			_ = c.w.Encode(Reply{})
			return ErrPlayback
		}
		reply.OK = true
		if err = c.w.Encode(reply); err != nil {
			return err
		}
	}
}
