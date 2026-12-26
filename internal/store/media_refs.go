package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"

	"kernpad/internal/model"
)

// ErrMediaInUse is returned when deleting media that is still referenced by
// one or more contents. The caller should surface the referencing contents so
// the user can unlink them first.
var ErrMediaInUse = errors.New("media in use")

var mediaURLRe = regexp.MustCompile(`/media/([A-Za-z0-9][A-Za-z0-9/_.-]*)`)

// MediaRef is a content that references a media item.
type MediaRef struct {
	ContentID string `json:"content_id"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	Slug      string `json:"slug"`
	Status    string `json:"status"`
}

// RebuildMediaRefs recomputes the reference rows for one content. It is called
// after every content write so deletion can be blocked safely.
func (s *Store) RebuildMediaRefs(ctx context.Context, contentID, html, coverID string) error {
	ids := map[string]bool{}
	for _, m := range mediaURLRe.FindAllStringSubmatch(html, -1) {
		p := strings.TrimRight(m[1], ".,;:!?)]}\"'")
		var id string
		if err := s.DB.QueryRowContext(ctx, `SELECT id FROM kp_media WHERE path=?`, p).Scan(&id); err == nil && id != "" {
			ids[id] = true
		}
	}
	if coverID != "" {
		ids[coverID] = true
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM kp_media_refs WHERE content_id=?`, contentID); err != nil {
		return err
	}
	insert := s.DB.D.InsertIgnore("kp_media_refs", "media_id", "content_id", "created_at")
	for id := range ids {
		if _, err := s.DB.ExecContext(ctx, insert, id, contentID, Now()); err != nil {
			return err
		}
	}
	return nil
}

// RebuildAllMediaRefs backfills the reference table for existing contents.
func (s *Store) RebuildAllMediaRefs(ctx context.Context) (int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, content_html, COALESCE(cover_media_id,'') FROM kp_content`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type item struct{ id, html, cover string }
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.html, &it.cover); err != nil {
			return 0, err
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, it := range items {
		if err := s.RebuildMediaRefs(ctx, it.id, it.html, it.cover); err != nil {
			return 0, err
		}
	}
	return len(items), nil
}

// MediaRefCounts returns usage counts keyed by media id.
func (s *Store) MediaRefCounts(ctx context.Context, ids []string) (map[string]int, error) {
	out := map[string]int{}
	if len(ids) == 0 {
		return out, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT media_id, COUNT(*) FROM kp_media_refs WHERE media_id IN (`+ph+`) GROUP BY media_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// MediaRefContents lists the contents referencing a media item.
func (s *Store) MediaRefContents(ctx context.Context, mediaID string) ([]MediaRef, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id,c.title,c.type,c.slug,c.status FROM kp_media_refs r
		JOIN kp_content c ON c.id=r.content_id WHERE r.media_id=? ORDER BY c.updated_at DESC LIMIT 50`, mediaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaRef
	for rows.Next() {
		var m MediaRef
		if err := rows.Scan(&m.ContentID, &m.Title, &m.Type, &m.Slug, &m.Status); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MediaUsage returns how many contents reference a media item.
func (s *Store) MediaUsage(ctx context.Context, mediaID string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_media_refs WHERE media_id=?`, mediaID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

// FeaturedPosts returns published posts flagged as featured.
func (s *Store) FeaturedPosts(ctx context.Context, limit int) ([]*model.Content, error) {
	if limit <= 0 || limit > 12 {
		limit = 3
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+contentCols+` FROM kp_content c JOIN kp_users u ON u.id=c.author_id
		WHERE c.type='post' AND c.status='published' AND c.featured=1 AND c.deleted_at IS NULL
		ORDER BY c.pinned DESC, COALESCE(c.published_at,c.updated_at) DESC LIMIT ?`, limit)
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

// SetContentFlags updates the pinned/featured flags without bumping the
// revision version (they are presentation metadata, not content edits).
func (s *Store) SetContentFlags(ctx context.Context, id string, pinned, featured *bool) error {
	var sets []string
	var args []any
	if pinned != nil {
		sets = append(sets, "pinned=?")
		args = append(args, b2i(*pinned))
	}
	if featured != nil {
		sets = append(sets, "featured=?")
		args = append(args, b2i(*featured))
	}
	if len(sets) == 0 {
		return nil
	}
	args = append(args, Now(), id)
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_content SET `+strings.Join(sets, ",")+`, updated_at=? WHERE id=?`, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
