package store

import (
	"context"
	"strings"

	"kernpad/internal/db"
	"kernpad/internal/model"
	"kernpad/internal/textseg"
)

// searchTokens tokenises text with the built-in CJK dictionary plus any
// user-defined words from the search.cjk_dict setting.
func (s *Store) searchTokens(ctx context.Context, text string) []string {
	var extra []string
	if st := s.Settings(ctx); st != nil {
		if raw := strings.TrimSpace(st["search.cjk_dict"]); raw != "" {
			extra = strings.FieldsFunc(raw, func(r rune) bool {
				return r == ',' || r == '，' || r == ';' || r == '；' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
			})
		}
	}
	return textseg.TokensWithWords(text, extra)
}

type SearchHit struct {
	Content *model.Content `json:"content"`
	Snippet string         `json:"snippet"`
}

// Search returns ranked hits for the public search page. FTS5 (when the
// migration created the index) ranks with bm25 and falls back to the bigram
// LIKE scan if the virtual table is missing or the query is rejected.
func (s *Store) Search(ctx context.Context, query string, limit int) ([]SearchHit, error) {
	hits, _, err := s.SearchPage(ctx, query, 1, limit)
	return hits, err
}

// SearchPage is Search with offset pagination; total is the full match count.
func (s *Store) SearchPage(ctx context.Context, query string, page, size int) ([]SearchHit, int, error) {
	tokens := s.searchTokens(ctx, query)
	if len(tokens) == 0 {
		return nil, 0, nil
	}
	if len(tokens) > 8 {
		tokens = tokens[:8]
	}
	if size <= 0 || size > 50 {
		size = 20
	}
	if page <= 0 {
		page = 1
	}
	offset := (page - 1) * size

	ids, err := s.searchIDs(ctx, tokens, size, offset)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.searchCount(ctx, tokens)
	if err != nil {
		return nil, 0, err
	}
	if len(ids) == 0 {
		return []SearchHit{}, total, nil
	}
	out := make([]SearchHit, 0, len(ids))
	for _, id := range ids {
		row := s.DB.QueryRowContext(ctx, `SELECT `+contentCols+` FROM kp_content c
			JOIN kp_users u ON u.id=c.author_id
			WHERE c.id=? AND c.status='published' AND c.deleted_at IS NULL`, id)
		c, err := scanContent(row)
		if err != nil {
			continue
		}
		out = append(out, SearchHit{Content: c, Snippet: snippet(c.ContentRaw, tokens, 120)})
	}
	return out, total, nil
}

// CountSearch returns the number of published documents matching the query.
func (s *Store) CountSearch(ctx context.Context, query string) (int, error) {
	tokens := s.searchTokens(ctx, query)
	if len(tokens) == 0 {
		return 0, nil
	}
	if len(tokens) > 8 {
		tokens = tokens[:8]
	}
	return s.searchCount(ctx, tokens)
}

func (s *Store) ftsAvailable(ctx context.Context) bool {
	s.ftsOnce.Do(func() {
		var n int
		err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name='kp_search_fts'`).Scan(&n)
		s.ftsOK = err == nil && n > 0
	})
	return s.ftsOK
}

func sanitizeToken(t string) string {
	t = strings.TrimSpace(t)
	t = strings.ReplaceAll(t, `"`, "")
	t = strings.ReplaceAll(t, "*", "")
	return t
}

// hasCJK reports whether any token contains non-ASCII runes (e.g. Chinese).
// MySQL/PG native full-text tokenizers treat a whole CJK run as one token, so
// those queries go straight to the bigram index fallback for reliable recall.
func hasCJK(tokens []string) bool {
	for _, t := range tokens {
		for _, r := range t {
			if r > 127 {
				return true
			}
		}
	}
	return false
}

func (s *Store) searchIDs(ctx context.Context, tokens []string, limit, offset int) ([]string, error) {
	cjk := hasCJK(tokens)
	if cjk && s.cjkIndexEnabled(ctx) {
		return s.searchTokenIDs(ctx, tokens, limit, offset)
	}
	if s.DB.D.Driver == db.MySQL && !cjk {
		rows, err := s.DB.QueryContext(ctx, `SELECT c.id FROM kp_content c JOIN kp_users u ON u.id=c.author_id
			WHERE c.status='published' AND c.deleted_at IS NULL
			AND MATCH(c.title,c.excerpt,c.content_raw) AGAINST (? IN NATURAL LANGUAGE MODE)
			ORDER BY MATCH(c.title,c.excerpt,c.content_raw) AGAINST (? IN NATURAL LANGUAGE MODE) DESC, COALESCE(c.published_at,c.created_at) DESC LIMIT ? OFFSET ?`,
			strings.Join(tokens, " "), strings.Join(tokens, " "), limit, offset)
		if err == nil {
			defer rows.Close()
			var ids []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					return nil, err
				}
				ids = append(ids, id)
			}
			if len(ids) > 0 {
				return ids, rows.Err()
			}
		}
	}
	if s.DB.D.Driver == db.Postgres && !cjk {
		q := strings.Join(tokens, " ")
		rows, err := s.DB.QueryContext(ctx, `SELECT c.id FROM kp_content c JOIN kp_users u ON u.id=c.author_id
			WHERE c.status='published' AND c.deleted_at IS NULL
			AND to_tsvector('simple', coalesce(c.title,'') || ' ' || coalesce(c.excerpt,'') || ' ' || coalesce(c.content_raw,'')) @@ plainto_tsquery('simple', ?)
			ORDER BY ts_rank(to_tsvector('simple', coalesce(c.title,'') || ' ' || coalesce(c.excerpt,'') || ' ' || coalesce(c.content_raw,'')), plainto_tsquery('simple', ?)) DESC,
			COALESCE(c.published_at,c.created_at) DESC LIMIT ? OFFSET ?`, q, q, limit, offset)
		if err == nil {
			defer rows.Close()
			var ids []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					return nil, err
				}
				ids = append(ids, id)
			}
			if len(ids) > 0 {
				return ids, rows.Err()
			}
		}
	}
	if s.ftsAvailable(ctx) {
		quoted := make([]string, 0, len(tokens))
		for _, t := range tokens {
			if t = sanitizeToken(t); t != "" {
				quoted = append(quoted, `"`+t+`"`)
			}
		}
		if len(quoted) > 0 {
			match := strings.Join(quoted, " AND ")
			rows, err := s.DB.QueryContext(ctx, `SELECT content_id FROM kp_search_fts
				WHERE kp_search_fts MATCH ? ORDER BY bm25(kp_search_fts) LIMIT ? OFFSET ?`, match, limit, offset)
			if err == nil {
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
		}
	}
	if err := s.EnsureSearchTokens(ctx); err == nil && len(tokens) > 0 {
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
		if err == nil {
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
	}
	// Fallback: every token must appear in the pre-tokenised column.
	var where []string
	var args []any
	for _, t := range tokens {
		where = append(where, "si.tokens LIKE ?")
		args = append(args, "% "+t+" %")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id FROM kp_content c
		JOIN kp_users u ON u.id=c.author_id
		JOIN kp_search_index si ON si.content_id=c.id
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

func (s *Store) searchCount(ctx context.Context, tokens []string) (int, error) {
	cjk := hasCJK(tokens)
	if cjk && s.cjkIndexEnabled(ctx) {
		return s.searchTokenCount(ctx, tokens)
	}
	if s.DB.D.Driver == db.MySQL && !cjk {
		var n int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_content c JOIN kp_users u ON u.id=c.author_id
			WHERE c.status='published' AND c.deleted_at IS NULL
			AND MATCH(c.title,c.excerpt,c.content_raw) AGAINST (? IN NATURAL LANGUAGE MODE)`,
			strings.Join(tokens, " ")).Scan(&n); err == nil && n > 0 {
			return n, nil
		}
	}
	if s.DB.D.Driver == db.Postgres && !cjk {
		var n int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_content c JOIN kp_users u ON u.id=c.author_id
			WHERE c.status='published' AND c.deleted_at IS NULL
			AND to_tsvector('simple', coalesce(c.title,'') || ' ' || coalesce(c.excerpt,'') || ' ' || coalesce(c.content_raw,'')) @@ plainto_tsquery('simple', ?)`,
			strings.Join(tokens, " ")).Scan(&n); err == nil && n > 0 {
			return n, nil
		}
	}
	if s.ftsAvailable(ctx) {
		quoted := make([]string, 0, len(tokens))
		for _, t := range tokens {
			if t = sanitizeToken(t); t != "" {
				quoted = append(quoted, `"`+t+`"`)
			}
		}
		if len(quoted) > 0 {
			var n int
			err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_search_fts WHERE kp_search_fts MATCH ?`,
				strings.Join(quoted, " AND ")).Scan(&n)
			if err == nil {
				return n, nil
			}
		}
	}
	if err := s.EnsureSearchTokens(ctx); err == nil && len(tokens) > 0 {
		where := make([]string, 0, len(tokens))
		args := make([]any, 0, len(tokens))
		for _, t := range tokens {
			where = append(where, "EXISTS (SELECT 1 FROM kp_search_tokens st WHERE st.content_id=c.id AND st.token=?)")
			args = append(args, t)
		}
		var n int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_content c
			WHERE c.status='published' AND c.deleted_at IS NULL AND `+strings.Join(where, " AND "), args...).Scan(&n); err == nil {
			return n, nil
		}
	}
	var where []string
	var args []any
	for _, t := range tokens {
		where = append(where, "si.tokens LIKE ?")
		args = append(args, "% "+t+" %")
	}
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_content c
		JOIN kp_search_index si ON si.content_id=c.id
		WHERE c.status='published' AND c.deleted_at IS NULL AND `+strings.Join(where, " AND "), args...).Scan(&n)
	return n, err
}

// snippet returns at most n runes of plain text centred on the first token hit.
func snippet(raw string, tokens []string, n int) string {
	text := []rune(stripMarkup(raw))
	if len(text) <= n {
		return strings.TrimSpace(string(text))
	}
	runes := strings.ToLower(string(text))
	hit := -1
	for _, t := range tokens {
		if b := strings.Index(runes, t); b >= 0 {
			hit = len([]rune(runes[:b]))
			break
		}
	}
	start := 0
	if hit > n/3 {
		start = hit - n/3
	}
	end := start + n
	if end > len(text) {
		end = len(text)
		start = end - n
	}
	if start < 0 {
		start = 0
	}
	out := strings.TrimSpace(string(text[start:end]))
	if start > 0 {
		out = "..." + out
	}
	if end < len(text) {
		out += "..."
	}
	return out
}

func stripMarkup(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}
