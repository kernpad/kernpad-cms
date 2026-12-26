package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// CreateEmailOTP stores a hashed one-time code keyed by the login challenge id.
func (s *Store) CreateEmailOTP(ctx context.Context, id, codeHash string, ttl time.Duration) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_email_otp(id,code_hash,expires_at,attempts,created_at) VALUES(?,?,?,0,?)`,
		id, codeHash, FormatTime(time.Now().Add(ttl)), Now())
	return err
}

// ConsumeEmailOTP marks an attempt and returns true when the hash matches and
// the code has not expired. A successful match burns the row.
func (s *Store) ConsumeEmailOTP(ctx context.Context, id, codeHash string) (bool, error) {
	var stored, expires string
	var attempts int
	err := s.DB.QueryRowContext(ctx, `SELECT code_hash,expires_at,attempts FROM kp_email_otp WHERE id=?`, id).
		Scan(&stored, &expires, &attempts)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, err
	}
	if attempts >= 5 || ParseTime(expires).Before(time.Now()) {
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_email_otp WHERE id=?`, id)
		return false, ErrNotFound
	}
	if stored != codeHash {
		_, _ = s.DB.ExecContext(ctx, `UPDATE kp_email_otp SET attempts=attempts+1 WHERE id=?`, id)
		return false, nil
	}
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_email_otp WHERE id=?`, id)
	return true, nil
}
