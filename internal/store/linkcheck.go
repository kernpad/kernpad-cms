package store

import (
	"context"
	"time"

	"github.com/oklog/ulid/v2"
)

// LinkCheck is one probe of an internal URL.
type LinkCheck struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Status    int    `json:"status"`
	OK        bool   `json:"ok"`
	Err       string `json:"error,omitempty"`
	CheckedAt string `json:"checked_at"`
}

// RecordLinkCheck stores a probe result.
func (s *Store) RecordLinkCheck(ctx context.Context, url string, status int, ok bool, errMsg string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_link_checks (id,url,status,ok,err,checked_at) VALUES (?,?,?,?,?,?)`,
		ulid.Make().String(), url, status, ok, errMsg, time.Now().UTC().Format(time.RFC3339))
	return err
}

// LinkReport returns the newest row per URL, broken first.
func (s *Store) LinkReport(ctx context.Context, limit int) ([]LinkCheck, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,url,status,ok,err,checked_at FROM kp_link_checks ORDER BY checked_at DESC LIMIT ?`, limit*3)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	out := make([]LinkCheck, 0, limit)
	for rows.Next() {
		var l LinkCheck
		if err := rows.Scan(&l.ID, &l.URL, &l.Status, &l.OK, &l.Err, &l.CheckedAt); err != nil {
			return nil, err
		}
		if seen[l.URL] {
			continue
		}
		seen[l.URL] = true
		out = append(out, l)
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// ClearLinkChecks removes all stored probe results.
func (s *Store) ClearLinkChecks(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_link_checks`)
	return err
}
