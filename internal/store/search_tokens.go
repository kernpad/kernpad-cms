package store

import (
	"context"
	"database/sql"
	"strings"
)

type searchTokenExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func normalizeTokenSet(tokens []string) []string {
	seen := make(map[string]bool, len(tokens))
	out := make([]string, 0, len(tokens))
	for _, t := range tokens {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if rs := []rune(t); len(rs) > 190 {
			t = string(rs[:190])
		}
		if seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

func insertSearchTokenRows(ctx context.Context, ex searchTokenExecer, contentID string, tokens []string) error {
	tokens = normalizeTokenSet(tokens)
	const batch = 100
	for start := 0; start < len(tokens); start += batch {
		end := start + batch
		if end > len(tokens) {
			end = len(tokens)
		}
		part := tokens[start:end]
		var b strings.Builder
		b.WriteString("INSERT INTO kp_search_tokens (content_id, token) VALUES ")
		args := make([]any, 0, len(part)*2)
		for i, t := range part {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString("(?,?)")
			args = append(args, contentID, t)
		}
		if _, err := ex.ExecContext(ctx, b.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

// replaceSearchTokens atomically refreshes one content item's inverted-index rows.
func (s *Store) replaceSearchTokens(ctx context.Context, contentID string, tokens []string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM kp_search_tokens WHERE content_id=?`, contentID); err != nil {
		return err
	}
	if err := insertSearchTokenRows(ctx, tx, contentID, tokens); err != nil {
		return err
	}
	return tx.Commit()
}

// EnsureSearchTokens backfills the inverted index for databases upgraded from
// pre-v17 versions (tokens come from the existing portable token index).
func (s *Store) EnsureSearchTokens(ctx context.Context) error {
	s.searchTokMu.Lock()
	defer s.searchTokMu.Unlock()
	var indexed, tokened int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_search_index`).Scan(&indexed); err != nil {
		return err
	}
	if indexed == 0 {
		return nil
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT content_id) FROM kp_search_tokens`).Scan(&tokened); err != nil {
		return err
	}
	if tokened >= indexed {
		return nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT content_id, tokens FROM kp_search_index`)
	if err != nil {
		return err
	}
	type row struct{ id, tokens string }
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.tokens); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM kp_search_tokens`); err != nil {
		return err
	}
	for _, r := range all {
		if err := insertSearchTokenRows(ctx, tx, r.id, strings.Fields(r.tokens)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
