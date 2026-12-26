package store

import (
	"context"
	"time"

	"kernpad/internal/model"
)

// RecordSearch stores a search query and its result count.
func (s *Store) RecordSearch(ctx context.Context, query string, results int) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_search_logs(id,query,results,created_at) VALUES(?,?,?,?)`,
		newID(), query, results, FormatTime(time.Now().UTC()))
	return err
}

// SearchStats aggregates queries for the admin report.
type SearchStats struct {
	Total   int           `json:"total"`
	Zero    int           `json:"zero"`
	Top     []SearchCount `json:"top"`
	ZeroTop []SearchCount `json:"zero_top"`
	ByDay   []SearchCount `json:"by_day"`
}

// SearchCount is a labelled count.
type SearchCount struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// SearchReport returns the last N days of search stats.
func (s *Store) SearchReport(ctx context.Context, days int) (SearchStats, error) {
	var out SearchStats
	if days <= 0 {
		days = 30
	}
	cutoff := FormatTime(time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour))
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_search_logs WHERE created_at>=?`, cutoff).Scan(&out.Total)
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_search_logs WHERE created_at>=? AND results=0`, cutoff).Scan(&out.Zero)
	out.Top = s.searchCounts(ctx, cutoff, `results>0`, 10)
	out.ZeroTop = s.searchCounts(ctx, cutoff, `results=0`, 10)
	rows, err := s.DB.QueryContext(ctx, `SELECT substr(created_at,1,10) d, COUNT(*) FROM kp_search_logs WHERE created_at>=? GROUP BY d ORDER BY d`, cutoff)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var c SearchCount
			if rows.Scan(&c.Label, &c.Count) == nil {
				out.ByDay = append(out.ByDay, c)
			}
		}
	}
	return out, nil
}

func (s *Store) searchCounts(ctx context.Context, cutoff, cond string, limit int) []SearchCount {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT query, COUNT(*) c FROM kp_search_logs WHERE created_at>=? AND `+cond+` GROUP BY query ORDER BY c DESC LIMIT ?`,
		cutoff, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []SearchCount
	for rows.Next() {
		var c SearchCount
		if rows.Scan(&c.Label, &c.Count) == nil {
			out = append(out, c)
		}
	}
	return out
}

// Translations returns sibling translations sharing the group.
func (s *Store) Translations(ctx context.Context, groupID, excludeID string) ([]*model.Content, error) {
	if groupID == "" {
		return nil, nil
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+contentCols+` FROM kp_content c LEFT JOIN kp_users u ON u.id=c.author_id
		 WHERE c.group_id=? AND c.id<>? AND c.deleted_at IS NULL AND c.status='published' ORDER BY c.lang`, groupID, excludeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Content
	for rows.Next() {
		c, err := scanContent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SourceForGroup returns the original-language content of a translation group.
// Unlike Translations it does not require the source to be published, because
// editors sync paragraphs while the source may still be a draft.
func (s *Store) SourceForGroup(ctx context.Context, groupID, lang string) (*model.Content, error) {
	if groupID == "" {
		return nil, ErrNotFound
	}
	row := s.DB.QueryRowContext(ctx,
		`SELECT `+contentCols+` FROM kp_content c LEFT JOIN kp_users u ON u.id=c.author_id
		 WHERE c.group_id=? AND c.lang<>? AND c.deleted_at IS NULL ORDER BY c.updated_at DESC LIMIT 1`, groupID, lang)
	c, err := scanContent(row)
	if err != nil {
		return nil, err
	}
	return c, nil
}
