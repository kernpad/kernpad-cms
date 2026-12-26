package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"kernpad/internal/model"
)

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// CreateSession issues a new session. Only the SHA-256 of the token is stored.
func (s *Store) CreateSession(ctx context.Context, userID, ip, ua string, ttl time.Duration) (string, *model.Session, error) {
	token := randomToken()
	csrf := randomToken()
	now := time.Now().UTC()
	sess := &model.Session{
		ID:        newID(),
		UserID:    userID,
		CSRF:      csrf,
		ExpiresAt: now.Add(ttl),
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_sessions(id,user_id,token_hash,csrf_token,ip,user_agent,created_at,last_seen_at,expires_at)
		VALUES(?,?,?,?,?,?,?,?,?)`, sess.ID, userID, tokenHash(token), csrf, ip, ua, FormatTime(now), FormatTime(now), FormatTime(sess.ExpiresAt))
	if err != nil {
		return "", nil, err
	}
	return token, sess, nil
}

// SessionByToken returns the live session and its user, sliding last_seen_at.
func (s *Store) SessionByToken(ctx context.Context, token string) (*model.Session, *model.User, error) {
	if token == "" {
		return nil, nil, ErrNotFound
	}
	row := s.DB.QueryRowContext(ctx, `SELECT s.id,s.user_id,s.csrf_token,s.expires_at,`+userColsU+`
		FROM kp_sessions s JOIN kp_users u ON u.id = s.user_id WHERE s.token_hash=?`, tokenHash(token))
	var sess model.Session
	var expires string
	var u model.User
	var created, updated string
	var avatar, lastLogin sql.NullString
	err := row.Scan(&sess.ID, &sess.UserID, &sess.CSRF, &expires,
		&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.DisplayName, &u.Role, &u.Status,
		&avatar, &u.Bio, &created, &updated, &lastLogin)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	sess.ExpiresAt = ParseTime(expires)
	if time.Now().After(sess.ExpiresAt) {
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_sessions WHERE id=?`, sess.ID)
		return nil, nil, ErrNotFound
	}
	if u.Status != "active" {
		return nil, nil, ErrForbidden
	}
	u.AvatarID = avatar.String
	u.CreatedAt = ParseTime(created)
	u.UpdatedAt = ParseTime(updated)
	u.LastLoginAt = ParseTimePtr(lastLogin)
	_, _ = s.DB.ExecContext(ctx, `UPDATE kp_sessions SET last_seen_at=? WHERE id=?`, Now(), sess.ID)
	return &sess, &u, nil
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_sessions WHERE token_hash=?`, tokenHash(token))
	return err
}

func (s *Store) DeleteUserSessions(ctx context.Context, userID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_sessions WHERE user_id=?`, userID)
	return err
}

func (s *Store) CleanupSessions(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM kp_sessions WHERE expires_at < ?`, Now())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SessionInfo is a session row for the account security page.
type SessionInfo struct {
	ID         string    `json:"id"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// ListUserSessions returns live sessions ordered by most recent activity.
func (s *Store) ListUserSessions(ctx context.Context, userID string) ([]SessionInfo, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,ip,user_agent,created_at,last_seen_at,expires_at
		FROM kp_sessions WHERE user_id=? AND expires_at > ? ORDER BY last_seen_at DESC`, userID, Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionInfo
	for rows.Next() {
		var it SessionInfo
		var created, seen, expires string
		var ip, ua sql.NullString
		if err := rows.Scan(&it.ID, &ip, &ua, &created, &seen, &expires); err != nil {
			return nil, err
		}
		it.IP = ip.String
		it.UserAgent = ua.String
		it.CreatedAt = ParseTime(created)
		it.LastSeenAt = ParseTime(seen)
		it.ExpiresAt = ParseTime(expires)
		out = append(out, it)
	}
	return out, rows.Err()
}

// DeleteSessionByID revokes one session owned by the user.
func (s *Store) DeleteSessionByID(ctx context.Context, userID, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM kp_sessions WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteOtherSessions keeps the current session and revokes all others.
func (s *Store) DeleteOtherSessions(ctx context.Context, userID, keepID string) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM kp_sessions WHERE user_id=? AND id<>?`, userID, keepID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
