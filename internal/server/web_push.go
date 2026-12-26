package server

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"kernpad/internal/ids"
)

type pushSubscription struct {
	ID        string `json:"id"`
	Endpoint  string `json:"endpoint"`
	P256dh    string `json:"p256dh"`
	Auth      string `json:"auth"`
	UserAgent string `json:"user_agent,omitempty"`
	CreatedAt string `json:"created_at"`
}

func b64u(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func b64uDecode(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, "=")
	s = strings.ReplaceAll(s, "+", "-")
	s = strings.ReplaceAll(s, "/", "_")
	return base64.RawURLEncoding.DecodeString(s)
}

// vapidKeys returns the VAPID keypair, creating and persisting one on first use.
func (s *Server) vapidKeys() (*ecdsa.PrivateKey, string, error) {
	ctx := context.Background()
	privB64 := s.Store.Setting(ctx, "push.vapid_private")
	pubB64 := s.Store.Setting(ctx, "push.vapid_public")
	if privB64 != "" && pubB64 != "" {
		db, err := b64uDecode(privB64)
		if err == nil && len(db) == 32 {
			d := new(big.Int).SetBytes(db)
			x, y := elliptic.P256().ScalarBaseMult(db)
			priv := &ecdsa.PrivateKey{PublicKey: ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, D: d}
			return priv, pubB64, nil
		}
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}
	pubBytes := elliptic.Marshal(elliptic.P256(), priv.X, priv.Y)
	dBytes := priv.D.FillBytes(make([]byte, 32))
	pubB64 = b64u(pubBytes)
	if err := s.Store.SetSettings(ctx, map[string]string{
		"push.vapid_private": b64u(dBytes), "push.vapid_public": pubB64,
	}); err != nil {
		return nil, "", err
	}
	return priv, pubB64, nil
}

func (s *Server) apiPushKey(w http.ResponseWriter, r *http.Request) {
	_, pub, err := s.vapidKeys()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "key_failed", err.Error())
		return
	}
	st := s.Store.Settings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":    st["push.enabled"] == "1",
		"public_key": pub,
	})
}

func validPushEndpoint(ep string) bool {
	ep = strings.TrimSpace(ep)
	if len(ep) < 12 || len(ep) > 1024 {
		return false
	}
	return strings.HasPrefix(ep, "https://") || strings.HasPrefix(ep, "http://127.0.0.1") || strings.HasPrefix(ep, "http://localhost")
}

func (s *Server) apiPushSubscribe(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req struct {
		Endpoint  string `json:"endpoint"`
		P256dh    string `json:"p256dh"`
		Auth      string `json:"auth"`
		UserAgent string `json:"user_agent"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if !validPushEndpoint(req.Endpoint) {
		writeError(w, http.StatusBadRequest, "bad_endpoint", "推送地址无效（必须是 https）")
		return
	}
	kb, err1 := b64uDecode(req.P256dh)
	ab, err2 := b64uDecode(req.Auth)
	if err1 != nil || err2 != nil || len(kb) != 65 || len(ab) < 16 {
		writeError(w, http.StatusBadRequest, "bad_keys", "订阅密钥格式不正确")
		return
	}
	ua := strings.TrimSpace(req.UserAgent)
	if ua == "" {
		ua = r.UserAgent()
	}
	if len(ua) > 200 {
		ua = ua[:200]
	}
	_, _ = s.Store.DB.ExecContext(r.Context(), "DELETE FROM kp_push_subscriptions WHERE endpoint = ?", req.Endpoint)
	_, err := s.Store.DB.ExecContext(r.Context(),
		"INSERT INTO kp_push_subscriptions (id, user_id, endpoint, p256dh, auth, user_agent, created_at) VALUES (?,?,?,?,?,?,?)",
		ids.New(), u.ID, req.Endpoint, req.P256dh, req.Auth, ua, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.audit(r, "push.subscribe", "push", u.ID, "订阅浏览器推送")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiPushSubscriptions(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	rows, err := s.Store.DB.QueryContext(r.Context(),
		"SELECT id, endpoint, p256dh, auth, user_agent, created_at FROM kp_push_subscriptions WHERE user_id = ? ORDER BY created_at DESC", u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	subs := []map[string]any{}
	for rows.Next() {
		var sub pushSubscription
		if err := rows.Scan(&sub.ID, &sub.Endpoint, &sub.P256dh, &sub.Auth, &sub.UserAgent, &sub.CreatedAt); err == nil {
			subs = append(subs, map[string]any{
				"id": sub.ID, "endpoint": sub.Endpoint, "user_agent": sub.UserAgent, "created_at": sub.CreatedAt,
			})
		}
	}
	st := s.Store.Settings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"items": subs, "count": len(subs), "enabled": st["push.enabled"] == "1"})
}

func (s *Server) apiPushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req struct {
		Endpoint string `json:"endpoint"`
		ID       string `json:"id"`
	}
	_ = decodeJSON(r, &req)
	if req.ID != "" {
		_, _ = s.Store.DB.ExecContext(r.Context(), "DELETE FROM kp_push_subscriptions WHERE id = ? AND user_id = ?", req.ID, u.ID)
	} else if req.Endpoint != "" {
		_, _ = s.Store.DB.ExecContext(r.Context(), "DELETE FROM kp_push_subscriptions WHERE endpoint = ? AND user_id = ?", req.Endpoint, u.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiPushTest(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	subs, err := s.pushUserSubs(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	sent := 0
	for _, sub := range subs {
		if err := s.sendPush(r.Context(), sub, map[string]any{
			"title": "Kernpad 测试通知",
			"body":  "如果你看到这条消息，浏览器推送已配置成功。",
			"url":   "/admin/",
		}); err == nil {
			sent++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscriptions": len(subs), "sent": sent})
}

type pushSub struct {
	ID, UserID, Endpoint, P256dh, Auth string
}

func (s *Server) pushUserSubs(ctx context.Context, userID string) ([]pushSub, error) {
	rows, err := s.Store.DB.QueryContext(ctx,
		"SELECT id, user_id, endpoint, p256dh, auth FROM kp_push_subscriptions WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pushSub
	for rows.Next() {
		var p pushSub
		if err := rows.Scan(&p.ID, &p.UserID, &p.Endpoint, &p.P256dh, &p.Auth); err == nil {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

func hkdfExtract(salt, ikm []byte) []byte {
	if len(salt) == 0 {
		salt = make([]byte, 32)
	}
	mac := hmac.New(sha256.New, salt)
	mac.Write(ikm)
	return mac.Sum(nil)
}

func hkdfExpand(prk, info []byte, n int) []byte {
	out := make([]byte, 0, n)
	t := []byte{}
	for counter := byte(1); len(out) < n; counter++ {
		mac := hmac.New(sha256.New, prk)
		mac.Write(t)
		mac.Write(info)
		mac.Write([]byte{counter})
		t = mac.Sum(nil)
		out = append(out, t...)
	}
	return out[:n]
}

func (s *Server) sendPush(ctx context.Context, sub pushSub, payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	uaPub, err := b64uDecode(sub.P256dh)
	if err != nil || len(uaPub) != 65 {
		return errors.New("bad p256dh")
	}
	auth, err := b64uDecode(sub.Auth)
	if err != nil || len(auth) < 16 {
		return errors.New("bad auth")
	}
	curve := ecdh.P256()
	remote, err := curve.NewPublicKey(uaPub)
	if err != nil {
		return err
	}
	ecdhPriv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	shared, err := ecdhPriv.ECDH(remote)
	if err != nil {
		return err
	}
	asPub := ecdhPriv.PublicKey().Bytes()
	keyInfo := append([]byte("WebPush: info\x00"), uaPub...)
	keyInfo = append(keyInfo, asPub...)
	ikm := hkdfExpand(hkdfExtract(auth, shared), keyInfo, 32)
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	cek := hkdfExpand(hkdfExtract(salt, ikm), []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := hkdfExpand(hkdfExtract(salt, ikm), []byte("Content-Encoding: nonce\x00"), 12)
	block, err := aes.NewCipher(cek)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	plaintext := append(body, 0x02)
	ciphertext := gcm.Seal(nil, nonce, plaintext, nil)
	var buf bytes.Buffer
	buf.Write(salt)
	rs := make([]byte, 4)
	binary.BigEndian.PutUint32(rs, 4096)
	buf.Write(rs)
	buf.WriteByte(byte(len(asPub)))
	buf.Write(asPub)
	buf.Write(ciphertext)

	priv, pub, err := s.vapidKeys()
	if err != nil {
		return err
	}
	jwt, err := s.vapidJWT(priv, sub.Endpoint)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+pub)
	req.Header.Set("Urgency", "normal")
	cl := &http.Client{Timeout: 10 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == 404 || resp.StatusCode == 410 {
		_, _ = s.Store.DB.ExecContext(context.Background(), "DELETE FROM kp_push_subscriptions WHERE id = ?", sub.ID)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("push endpoint returned %d", resp.StatusCode)
	}
	return nil
}

func (s *Server) vapidJWT(priv *ecdsa.PrivateKey, endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	aud := u.Scheme + "://" + u.Host
	st := s.Store.Settings(context.Background())
	sub := strings.TrimSpace(st["push.subject"])
	if sub == "" {
		email := strings.TrimSpace(st["site.email"])
		if email == "" {
			email = "admin@kernpad.local"
		}
		sub = "mailto:" + email
	}
	header := b64u([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims := map[string]any{"aud": aud, "exp": time.Now().Add(12 * time.Hour).Unix(), "sub": sub}
	cb, _ := json.Marshal(claims)
	signing := header + "." + b64u(cb)
	h := sha256.Sum256([]byte(signing))
	r, sv, err := ecdsa.Sign(rand.Reader, priv, h[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	sv.FillBytes(sig[32:])
	return signing + "." + b64u(sig), nil
}

// pushToAdmins sends a browser notification to all current admin subscriptions.
func (s *Server) pushToAdmins(title, body, link string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if s.Store.Setting(ctx, "push.enabled") != "1" {
			return
		}
		subs, err := s.pushAllSubs(ctx)
		if err != nil || len(subs) == 0 {
			return
		}
		for _, sub := range subs {
			_ = s.sendPush(ctx, sub, map[string]any{"title": title, "body": body, "url": link})
		}
	}()
}

func (s *Server) pushAllSubs(ctx context.Context) ([]pushSub, error) {
	rows, err := s.Store.DB.QueryContext(ctx, "SELECT id, user_id, endpoint, p256dh, auth FROM kp_push_subscriptions")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pushSub
	for rows.Next() {
		var p pushSub
		if err := rows.Scan(&p.ID, &p.UserID, &p.Endpoint, &p.P256dh, &p.Auth); err == nil {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}
