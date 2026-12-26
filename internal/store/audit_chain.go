package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
)

// auditCanon builds the stable string that is hashed for one audit entry.
// The timestamp is the stored text form so verification never re-parses it.
func auditCanon(id, action, objType, objID, detail, ts string) string {
	return id + "\x1f" + action + "\x1f" + objType + "\x1f" + objID + "\x1f" + detail + "\x1f" + ts
}

func auditHash(prev, canon string) string {
	sum := sha256.Sum256([]byte(prev + "\x1e" + canon))
	return hex.EncodeToString(sum[:])
}

// LastAuditHash returns the newest entry_hash (empty when the log has none).
func (s *Store) LastAuditHash(ctx context.Context) (string, error) {
	var h *string
	err := s.DB.QueryRowContext(ctx, "SELECT entry_hash FROM kp_audit ORDER BY created_at DESC, id DESC LIMIT 1").Scan(&h)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}
		return "", err
	}
	if h == nil {
		return "", nil
	}
	return *h, nil
}

// LastLoginIP returns the IP of the most recent successful login audit entry.
func (s *Store) LastLoginIP(ctx context.Context, userID string) string {
	var ip string
	_ = s.DB.QueryRowContext(ctx, "SELECT ip FROM kp_audit WHERE action = 'login' AND object_id = ? ORDER BY created_at DESC, id DESC LIMIT 1", userID).Scan(&ip)
	return ip
}

// ChainAnchorAt reports whether the row at 1-based position pos in the chain
// carries the given entry_hash. Used to check that a saved anchor is still an
// ancestor of the current chain after later entries were appended.
func (s *Store) ChainAnchorAt(ctx context.Context, pos int, head string) (bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT entry_hash FROM kp_audit ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	i := 0
	for rows.Next() {
		i++
		var h *string
		if err := rows.Scan(&h); err != nil {
			return false, err
		}
		if i == pos {
			return h != nil && *h == head, nil
		}
	}
	return false, rows.Err()
}

// VerifyAuditChain recomputes the hash chain over all rows in insertion order.
// Legacy rows written before hash chaining have no hash and are counted as unverifiable.
func (s *Store) VerifyAuditChain(ctx context.Context) (checked, legacy int, broken string, err error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, action, object_type, object_id, detail, created_at, prev_hash, entry_hash
		FROM kp_audit ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return 0, 0, "", err
	}
	defer rows.Close()
	prev := ""
	for rows.Next() {
		var id, action, objType, objID, detail, ca string
		var prevHash, entryHash *string
		if err := rows.Scan(&id, &action, &objType, &objID, &detail, &ca, &prevHash, &entryHash); err != nil {
			return checked, legacy, "", err
		}
		if entryHash == nil || *entryHash == "" {
			legacy++
			continue
		}
		want := auditHash(prev, auditCanon(id, action, objType, objID, detail, ca))
		if want != *entryHash {
			return checked, legacy, id, nil
		}
		if prevHash != nil && *prevHash != prev {
			return checked, legacy, id, nil
		}
		prev = want
		checked++
	}
	return checked, legacy, "", rows.Err()
}
