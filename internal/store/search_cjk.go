package store

import (
	"context"
	"strings"

	"kernpad/internal/db"
)

// RebuildSearchTokens rebuilds kp_search_tokens from kp_search_index and
// returns (content count, token row count). It is used by the v19 "Chinese
// index" admin action to make CJK token search immediately consistent after
// upgrades, without requiring MySQL ngram parser or PostgreSQL pg_trgm
// extensions.
func (s *Store) RebuildSearchTokens(ctx context.Context) (int, int, error) {
	s.searchTokMu.Lock()
	defer s.searchTokMu.Unlock()
	rows, err := s.DB.QueryContext(ctx, `SELECT content_id, tokens FROM kp_search_index`)
	if err != nil {
		return 0, 0, err
	}
	type row struct{ id, tokens string }
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.tokens); err != nil {
			rows.Close()
			return 0, 0, err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, err
	}
	rows.Close()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM kp_search_tokens`); err != nil {
		return 0, 0, err
	}
	tokens := 0
	for _, r := range all {
		ts := normalizeTokenSet(strings.Fields(r.tokens))
		if err := insertSearchTokenRows(ctx, tx, r.id, ts); err != nil {
			return 0, 0, err
		}
		tokens += len(ts)
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return len(all), tokens, nil
}

// searchTokenIDs searches the portable inverted index. Used for CJK queries on
// MySQL/PostgreSQL when the corresponding native-index settings are enabled,
// and by the fallback path on all drivers.
func (s *Store) searchTokenIDs(ctx context.Context, tokens []string, limit, offset int) ([]string, error) {
	if err := s.EnsureSearchTokens(ctx); err != nil || len(tokens) == 0 {
		return nil, err
	}
	where := make([]string, 0, len(tokens))
	args := make([]any, 0, len(tokens)+2)
	for _, t := range tokens {
		where = append(where, "EXISTS (SELECT 1 FROM kp_search_tokens st WHERE st.content_id=c.id AND st.token=?)")
		args = append(args, t)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id FROM kp_content c
		WHERE c.status='published' AND c.deleted_at IS NULL AND `+strings.Join(where, " AND ")+`
		ORDER BY CASE WHEN c.title LIKE ? THEN 0 ELSE 1 END, COALESCE(c.published_at,c.created_at) DESC LIMIT ? OFFSET ?`,
		append(args, "%"+tokens[0]+"%", limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) searchTokenCount(ctx context.Context, tokens []string) (int, error) {
	if err := s.EnsureSearchTokens(ctx); err != nil || len(tokens) == 0 {
		return 0, err
	}
	where := make([]string, 0, len(tokens))
	args := make([]any, 0, len(tokens))
	for _, t := range tokens {
		where = append(where, "EXISTS (SELECT 1 FROM kp_search_tokens st WHERE st.content_id=c.id AND st.token=?)")
		args = append(args, t)
	}
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_content c
		WHERE c.status='published' AND c.deleted_at IS NULL AND `+strings.Join(where, " AND "), args...).Scan(&n)
	return n, err
}

func (s *Store) cjkIndexEnabled(ctx context.Context) bool {
	st := s.Settings(ctx)
	switch s.DB.D.Driver {
	case db.MySQL:
		return st["search.mysql_ngram"] == "1"
	case db.Postgres:
		return st["search.pg_trgm"] == "1"
	}
	return false
}
