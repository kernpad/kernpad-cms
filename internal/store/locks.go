package store

import (
	"context"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/db"
)

// ---------- distributed locks (multi-instance workers) ----------

// AcquireLock tries to take a named lease. Expired leases are reclaimable and
// the same owner may refresh its own lease.
func (s *Store) AcquireLock(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	now := Now()
	until := FormatTime(time.Now().UTC().Add(ttl))
	upd := s.DB.D.Rebind(`UPDATE kp_locks SET owner=?, expires_at=? WHERE name=? AND (expires_at < ? OR owner=?)`)
	res, err := s.DB.ExecContext(ctx, upd, owner, until, name, now, owner)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return true, nil
	}
	var exists int
	if err := s.DB.QueryRowContext(ctx, s.DB.D.Rebind(`SELECT COUNT(*) FROM kp_locks WHERE name=?`), name).Scan(&exists); err != nil {
		return false, err
	}
	if exists > 0 {
		// Either held by another live owner, or it vanished between statements.
		res, err = s.DB.ExecContext(ctx, upd, owner, until, name, now, owner)
		if err != nil {
			return false, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return true, nil
		}
		return false, nil
	}
	ins := s.DB.D.Rebind(`INSERT INTO kp_locks(name, owner, expires_at) VALUES(?,?,?)`)
	if _, err := s.DB.ExecContext(ctx, ins, name, owner, until); err != nil {
		// Concurrent insert: retry the conditional update once.
		res, err2 := s.DB.ExecContext(ctx, upd, owner, until, name, now, owner)
		if err2 != nil {
			return false, err2
		}
		n, _ := res.RowsAffected()
		return n > 0, nil
	}
	return true, nil
}

// ReleaseLock releases a lease only if owned by owner.
func (s *Store) ReleaseLock(ctx context.Context, name, owner string) error {
	_, err := s.DB.ExecContext(ctx, s.DB.D.Rebind(`DELETE FROM kp_locks WHERE name=? AND owner=?`), name, owner)
	return err
}

// ---------- revision retention ----------

func (s *Store) pruneRevisionsTx(ctx context.Context, tx *db.Tx, contentID string) error {
	settings := s.Settings(ctx)
	limit := 50
	if v, err := strconv.Atoi(strings.TrimSpace(settings["content.revision_limit"])); err == nil && v > 0 {
		limit = v
	}
	if limit > 500 {
		limit = 500
	}
	days := 90
	if v, err := strconv.Atoi(strings.TrimSpace(settings["content.revision_days"])); err == nil && v > 0 {
		days = v
	}
	cutoff := FormatTime(time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour))
	rows, err := tx.QueryContext(ctx, `SELECT id, created_at FROM kp_revisions WHERE content_id=? ORDER BY created_at DESC, version DESC`, contentID)
	if err != nil {
		return err
	}
	var keep []string
	var drop []any
	for rows.Next() {
		var id, created string
		if err := rows.Scan(&id, &created); err != nil {
			rows.Close()
			return err
		}
		if len(keep) < limit && created >= cutoff {
			keep = append(keep, id)
		} else {
			drop = append(drop, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i := 0; i < len(drop); i += 200 {
		end := i + 200
		if end > len(drop) {
			end = len(drop)
		}
		chunk := drop[i:end]
		marks := make([]string, len(chunk))
		for j := range chunk {
			marks[j] = "?"
		}
		q := s.DB.D.Rebind(`DELETE FROM kp_revisions WHERE content_id=? AND id IN (` + strings.Join(marks, ",") + `)`)
		args := append([]any{contentID}, chunk...)
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return nil
}
