package home

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/skip2/go-qrcode"
	"zaiting/internal/online"
	"zaiting/internal/player"
)

type scanRequest struct {
	ID    string `json:"id"`
	Proof string `json:"proof"`
}

// A public music profile is not a browser session. Bind the in-flight
// verification to both the issuing browser and one particular dialog.
// Never expose upstream login keys or cookies to the player.
func (a *App) scanRequest(w http.ResponseWriter, r *http.Request) (string, string, error) {
	var req scanRequest
	if decode(r, &req) != nil || len(req.ID) != 32 {
		return "", "", player.ErrInvalid
	}
	if _, err := hex.DecodeString(req.ID); err != nil {
		return "", "", player.ErrInvalid
	}
	profile := r.Header.Get(identityHeader)
	// A delayed response to a replaced code must not overwrite the new cookie.
	cookie := "zt_qr_" + digest(profile + "\x00" + req.ID)[:16]
	var secret string
	if w != nil {
		secret = rand.Text()
		http.SetCookie(w, &http.Cookie{Name: cookie, Value: secret, Path: "/api/music/", MaxAge: 180,
			HttpOnly: true, Secure: strings.HasPrefix(a.cfg.Origin, "https:"), SameSite: http.SameSiteStrictMode})
	} else if c, err := r.Cookie(cookie); err == nil && c.Value != "" {
		secret = c.Value
	} else {
		return "", "", online.ErrNoQR
	}
	var login string
	if signed, err := r.Cookie(cookieName); err == nil {
		login = signed.Value
	}
	return digest(profile + "\x00" + secret + "\x00" + login + "\x00" + req.ID), req.Proof, nil
}

func (a *App) startNetease(w http.ResponseWriter, r *http.Request, n *online.Netease) (any, int, error) {
	attempt, proof, err := a.scanRequest(w, r)
	if err != nil || proof != "" {
		return nil, 400, player.ErrInvalid
	}
	link, err := n.StartAttempt(r.Context(), attempt)
	if err != nil {
		return nil, 502, err
	}
	image, err := qrcode.Encode(link, qrcode.Medium, 320)
	if err != nil {
		n.CancelAttempt(attempt)
		return nil, 502, errors.New("无法生成登录二维码，请重新扫码")
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(image); err != nil {
		n.CancelAttempt(attempt)
	}
	return nil, 0, nil
}

func (a *App) checkNetease(r *http.Request, n *online.Netease) (string, error) {
	attempt, proof, err := a.scanRequest(nil, r)
	if err != nil {
		return "", err
	}
	return n.PollAttempt(r.Context(), attempt, proof)
}

func (a *App) cancelNetease(r *http.Request, n *online.Netease) (any, int, error) {
	attempt, _, err := a.scanRequest(nil, r)
	if err != nil {
		return nil, 400, err
	}
	n.CancelAttempt(attempt)
	return object{"ok": true}, 200, nil
}
