package store

import (
	"context"
	"strings"
)

// SuggestTitles returns quick title matches for the search box. It deliberately
// avoids FTS so it stays cheap on every keystroke: prefix LIKE on title/slug,
// published content only.
func (s *Store) SuggestTitles(ctx context.Context, q string, limit int) ([]map[string]any, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 10 {
		limit = 8
	}
	like := "%" + strings.ReplaceAll(q, "%", "\\%") + "%"
	rows, err := s.DB.QueryContext(ctx,
		`SELECT c.id,c.title,c.slug,c.type,c.lang FROM kp_content c
		 WHERE c.status='published' AND c.deleted_at IS NULL
		   AND (c.title LIKE ? OR c.slug LIKE ?)
		 ORDER BY c.pinned DESC, c.updated_at DESC LIMIT ?`, like, like, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0, limit)
	for rows.Next() {
		var id, title, slug, typ, lang string
		if err := rows.Scan(&id, &title, &slug, &typ, &lang); err != nil {
			return nil, err
		}
		u := "/posts/" + slug
		if typ == "page" {
			u = "/" + slug
		} else if lang == "en" {
			u = "/en/posts/" + slug
		}
		out = append(out, map[string]any{"id": id, "title": title, "url": u, "type": typ})
	}
	return out, rows.Err()
}
