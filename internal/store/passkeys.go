package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

// Passkey is a stored WebAuthn credential.
type Passkey struct {
	ID         string
	UserID     string
	Name       string
	Credential webauthn.Credential
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// SavePasskey stores a new credential for a user.
func (s *Store) SavePasskey(ctx context.Context, userID, name string, cred webauthn.Credential) error {
	raw, err := json.Marshal(cred)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx,
		`INSERT INTO kp_passkeys (id,user_id,name,credential_json,created_at) VALUES (?,?,?,?,?)`,
		newID(), userID, name, string(raw), Now())
	return err
}

// PasskeysByUser lists credentials for a user.
func (s *Store) PasskeysByUser(ctx context.Context, userID string) ([]Passkey, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,user_id,name,credential_json,created_at,last_used_at FROM kp_passkeys WHERE user_id=? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Passkey
	for rows.Next() {
		var p Passkey
		var raw string
		var used sql.NullString
		if err := rows.Scan(&p.ID, &p.UserID, &p.Name, &raw, &p.CreatedAt, &used); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(raw), &p.Credential)
		if used.Valid {
			if t, err := time.Parse(time.RFC3339, used.String); err == nil {
				p.LastUsedAt = &t
			}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PasskeyByCredentialID finds the owner of a credential id.
func (s *Store) PasskeyByCredentialID(ctx context.Context, rawID []byte) (string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id, credential_json FROM kp_passkeys`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var userID, raw string
		if err := rows.Scan(&userID, &raw); err != nil {
			return "", err
		}
		var c webauthn.Credential
		if json.Unmarshal([]byte(raw), &c) == nil && string(c.ID) == string(rawID) {
			return userID, nil
		}
	}
	return "", sql.ErrNoRows
}

// TouchPasskey updates last_used_at.
func (s *Store) TouchPasskey(ctx context.Context, userID string, rawID []byte) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,credential_json FROM kp_passkeys WHERE user_id=?`, userID)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id, raw string
		if rows.Scan(&id, &raw) != nil {
			continue
		}
		var c webauthn.Credential
		if json.Unmarshal([]byte(raw), &c) == nil && string(c.ID) == string(rawID) {
			_, _ = s.DB.ExecContext(ctx, `UPDATE kp_passkeys SET last_used_at=? WHERE id=?`, Now(), id)
			return
		}
	}
}

// DeletePasskey removes one credential owned by the user.
func (s *Store) DeletePasskey(ctx context.Context, userID, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM kp_passkeys WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ErrPasskeyNotFound is returned by credential lookups.
var ErrPasskeyNotFound = errors.New("passkey not found")
