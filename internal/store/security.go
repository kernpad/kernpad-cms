package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"kernpad/internal/model"
)

// ---------- API tokens ----------

// APIToken is a long lived credential for scripts and integrations. Only the
// SHA-256 hash is persisted; the plain text token is returned exactly once.
type APIToken struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Scopes     string     `json:"scopes"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

func HashToken(plain string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(plain)))
	return hex.EncodeToString(sum[:])
}

// NewAPITokenPlain returns "kp_" plus 48 hex characters (24 random bytes).
func NewAPITokenPlain() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "kp_" + hex.EncodeToString(buf), nil
}

func (s *Store) CreateAPIToken(ctx context.Context, userID, name, scopes string, expiresAt *time.Time) (*APIToken, string, error) {
	plain, err := NewAPITokenPlain()
	if err != nil {
		return nil, "", err
	}
	t := &APIToken{
		ID:        newID(),
		UserID:    userID,
		Name:      strings.TrimSpace(name),
		Prefix:    plain[:10],
		Scopes:    strings.TrimSpace(scopes),
		CreatedAt: time.Now().UTC(),
		ExpiresAt: expiresAt,
	}
	if t.Name == "" {
		t.Name = "API Token"
	}
	if t.Scopes == "" {
		t.Scopes = "*"
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO kp_api_token(id,user_id,name,token_hash,prefix,scopes,expires_at,created_at)
		VALUES(?,?,?,?,?,?,?,?)`,
		t.ID, t.UserID, t.Name, HashToken(plain), t.Prefix, t.Scopes, nullTimeStr(t.ExpiresAt), FormatTime(t.CreatedAt))
	if err != nil {
		return nil, "", err
	}
	return t, plain, nil
}

func (s *Store) ListAPITokens(ctx context.Context, userID string) ([]APIToken, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,user_id,name,prefix,scopes,last_used_at,expires_at,created_at
		FROM kp_api_token WHERE user_id=? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		var t APIToken
		var last, exp sql.NullString
		var created string
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.Prefix, &t.Scopes, &last, &exp, &created); err != nil {
			return nil, err
		}
		t.LastUsedAt, t.ExpiresAt = ParseTimePtr(last), ParseTimePtr(exp)
		t.CreatedAt = ParseTime(created)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) RevokeAPIToken(ctx context.Context, userID, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM kp_api_token WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UserByAPIToken resolves a bearer token to its owner and refreshes last_used_at.
// Expired tokens and disabled users fail with ErrNotFound.
func (s *Store) UserByAPIToken(ctx context.Context, plain string) (*model.User, *APIToken, error) {
	hash := HashToken(plain)
	var t APIToken
	var last, exp sql.NullString
	var created string
	err := s.DB.QueryRowContext(ctx, `SELECT id,user_id,name,prefix,scopes,last_used_at,expires_at,created_at
		FROM kp_api_token WHERE token_hash=?`, hash).
		Scan(&t.ID, &t.UserID, &t.Name, &t.Prefix, &t.Scopes, &last, &exp, &created)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	t.LastUsedAt, t.ExpiresAt = ParseTimePtr(last), ParseTimePtr(exp)
	t.CreatedAt = ParseTime(created)
	if t.ExpiresAt != nil && t.ExpiresAt.Before(time.Now()) {
		return nil, nil, ErrNotFound
	}
	u, err := s.UserByID(ctx, t.UserID)
	if err != nil {
		return nil, nil, err
	}
	if u.Status != "active" {
		return nil, nil, ErrNotFound
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE kp_api_token SET last_used_at=? WHERE id=?`, Now(), t.ID)
	return u, &t, nil
}

// ---------- login challenges (two step authentication) ----------

const ChallengeTTL = 5 * time.Minute

func (s *Store) CreateLoginChallenge(ctx context.Context, userID string) (string, error) {
	id := newID()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_login_challenge(id,user_id,attempts,expires_at,created_at) VALUES(?,?,0,?,?)`,
		id, userID, FormatTime(time.Now().Add(ChallengeTTL)), Now())
	return id, err
}

// LoginChallenge returns the user id behind a pending challenge without
// consuming it.
func (s *Store) LoginChallenge(ctx context.Context, id string) (string, error) {
	var userID, expires string
	var attempts int
	err := s.DB.QueryRowContext(ctx, `SELECT user_id,expires_at,attempts FROM kp_login_challenge WHERE id=?`, id).
		Scan(&userID, &expires, &attempts)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	if ParseTime(expires).Before(time.Now()) || attempts >= 5 {
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_login_challenge WHERE id=?`, id)
		return "", ErrNotFound
	}
	return userID, nil
}

func (s *Store) TouchLoginChallenge(ctx context.Context, id string) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE kp_login_challenge SET attempts=attempts+1 WHERE id=?`, id)
}

func (s *Store) DeleteLoginChallenge(ctx context.Context, id string) {
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_login_challenge WHERE id=?`, id)
}

// ---------- TOTP and recovery codes ----------

func (s *Store) SetUserTOTP(ctx context.Context, id, secret string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_users SET totp_secret=?, updated_at=? WHERE id=?`, secret, Now(), id)
	return err
}

func (s *Store) UserTOTPSecret(ctx context.Context, id string) (string, error) {
	var secret string
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(totp_secret,'') FROM kp_users WHERE id=?`, id).Scan(&secret)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return secret, err
}

func (s *Store) ReplaceRecoveryCodes(ctx context.Context, userID string, hashes []string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM kp_totp_recovery WHERE user_id=?`, userID); err != nil {
		return err
	}
	for _, h := range hashes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO kp_totp_recovery(id,user_id,code_hash,created_at) VALUES(?,?,?,?)`,
			newID(), userID, h, Now()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) CountRecoveryCodes(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_totp_recovery WHERE user_id=? AND used_at IS NULL`, userID).Scan(&n)
	return n, err
}

// UseRecoveryCode marks a code as used. It reports false when the code is
// unknown or already spent, so callers can keep the same generic error.
func (s *Store) UseRecoveryCode(ctx context.Context, userID, hash string) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_totp_recovery SET used_at=? WHERE user_id=? AND code_hash=? AND used_at IS NULL`,
		Now(), userID, hash)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ---------- webhooks ----------

type Webhook struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	Secret    string    `json:"-"`
	Events    []string  `json:"events"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
}

type WebhookDelivery struct {
	ID           string     `json:"id"`
	WebhookID    string     `json:"webhook_id"`
	Event        string     `json:"event"`
	Payload      string     `json:"-"`
	Status       string     `json:"status"`
	Attempts     int        `json:"attempts"`
	ResponseCode int        `json:"response_code"`
	LastError    string     `json:"last_error"`
	NextRetryAt  *time.Time `json:"next_retry_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func (w *Webhook) Match(event string) bool {
	if !w.Active {
		return false
	}
	for _, e := range w.Events {
		if e == "*" || e == event {
			return true
		}
	}
	return false
}

func splitEvents(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (s *Store) CreateWebhook(ctx context.Context, url, secret string, events []string) (*Webhook, error) {
	w := &Webhook{ID: newID(), URL: strings.TrimSpace(url), Secret: secret, Events: events, Active: true, CreatedAt: time.Now().UTC()}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_webhook(id,url,secret,events,active,created_at) VALUES(?,?,?,?,1,?)`,
		w.ID, w.URL, w.Secret, strings.Join(events, ","), FormatTime(w.CreatedAt))
	return w, err
}

func scanWebhook(row interface{ Scan(...any) error }) (*Webhook, error) {
	var w Webhook
	var active int
	var created, events string
	if err := row.Scan(&w.ID, &w.URL, &w.Secret, &events, &active, &created); err != nil {
		return nil, err
	}
	w.Events = splitEvents(events)
	w.Active = active == 1
	w.CreatedAt = ParseTime(created)
	return &w, nil
}

func (s *Store) ListWebhooks(ctx context.Context) ([]*Webhook, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,url,secret,events,active,created_at FROM kp_webhook ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Webhook
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) UpdateWebhook(ctx context.Context, id, url, secret string, events []string, active bool) error {
	flag := 0
	if active {
		flag = 1
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_webhook SET url=?, secret=?, events=?, active=? WHERE id=?`,
		strings.TrimSpace(url), secret, strings.Join(events, ","), flag, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteWebhook(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_webhook WHERE id=?`, id)
	return err
}

func (s *Store) CreateWebhookDelivery(ctx context.Context, webhookID, event, payload string) (*WebhookDelivery, error) {
	d := &WebhookDelivery{ID: newID(), WebhookID: webhookID, Event: event, Payload: payload, Status: "pending", CreatedAt: time.Now().UTC()}
	d.UpdatedAt = d.CreatedAt
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_webhook_delivery(id,webhook_id,event,payload,status,attempts,created_at,updated_at)
		VALUES(?,?,?,?,?,0,?,?)`, d.ID, d.WebhookID, d.Event, d.Payload, d.Status, FormatTime(d.CreatedAt), FormatTime(d.UpdatedAt))
	return d, err
}

func (s *Store) ListWebhookDeliveries(ctx context.Context, webhookID string, limit int) ([]*WebhookDelivery, error) {
	q := `SELECT id,webhook_id,event,status,attempts,response_code,last_error,next_retry_at,created_at,updated_at FROM kp_webhook_delivery`
	args := []any{}
	if webhookID != "" {
		q += ` WHERE webhook_id=?`
		args = append(args, webhookID)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*WebhookDelivery
	for rows.Next() {
		var d WebhookDelivery
		var next sql.NullString
		var created, updated string
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.Event, &d.Status, &d.Attempts, &d.ResponseCode, &d.LastError, &next, &created, &updated); err != nil {
			return nil, err
		}
		d.NextRetryAt = ParseTimePtr(next)
		d.CreatedAt, d.UpdatedAt = ParseTime(created), ParseTime(updated)
		out = append(out, &d)
	}
	return out, rows.Err()
}

// DueDeliveries returns pending/failed deliveries whose retry time has passed.
func (s *Store) DueDeliveries(ctx context.Context, limit int) ([]*WebhookDelivery, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT d.id,d.webhook_id,d.event,d.payload,d.attempts,d.created_at
		FROM kp_webhook_delivery d JOIN kp_webhook w ON w.id=d.webhook_id
		WHERE d.status IN ('pending','failed') AND (d.next_retry_at IS NULL OR d.next_retry_at<=?)
		ORDER BY d.created_at ASC LIMIT ?`, Now(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*WebhookDelivery
	for rows.Next() {
		var d WebhookDelivery
		var created string
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.Event, &d.Payload, &d.Attempts, &created); err != nil {
			return nil, err
		}
		d.CreatedAt = ParseTime(created)
		out = append(out, &d)
	}
	return out, rows.Err()
}

func (s *Store) WebhookByID(ctx context.Context, id string) (*Webhook, error) {
	w, err := scanWebhook(s.DB.QueryRowContext(ctx, `SELECT id,url,secret,events,active,created_at FROM kp_webhook WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return w, err
}

func (s *Store) FinishDelivery(ctx context.Context, id, status string, attempts, code int, lastErr string, next *time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_webhook_delivery SET status=?,attempts=?,response_code=?,last_error=?,next_retry_at=?,updated_at=? WHERE id=?`,
		status, attempts, code, lastErr, nullTimeStr(next), Now(), id)
	return err
}

func nullTimeStr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return FormatTime(*t)
}

// ---------- password resets ----------

// CreatePasswordReset issues a 30 minute single-use token and returns the
// plain value for the email link. Older unused tokens are discarded.
func (s *Store) CreatePasswordReset(ctx context.Context, userID string) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	plain := hex.EncodeToString(buf)
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_password_reset WHERE user_id=? AND used_at IS NULL`, userID)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_password_reset(id,user_id,token_hash,expires_at,created_at) VALUES(?,?,?,?,?)`,
		newID(), userID, HashToken(plain), FormatTime(time.Now().Add(30*time.Minute)), Now())
	return plain, err
}

// ConsumePasswordReset validates and burns a token, returning its user id.
func (s *Store) ConsumePasswordReset(ctx context.Context, plain string) (string, error) {
	var id, userID, expires string
	err := s.DB.QueryRowContext(ctx, `SELECT id,user_id,expires_at FROM kp_password_reset WHERE token_hash=? AND used_at IS NULL`,
		HashToken(plain)).Scan(&id, &userID, &expires)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	if ParseTime(expires).Before(time.Now()) {
		return "", ErrNotFound
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_password_reset SET used_at=? WHERE id=? AND used_at IS NULL`, Now(), id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrNotFound
	}
	return userID, nil
}

// CleanupPasswordResets drops tokens older than 24 hours.
func (s *Store) CleanupPasswordResets(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_password_reset WHERE created_at < ?`, FormatTime(time.Now().Add(-24*time.Hour)))
	return err
}
