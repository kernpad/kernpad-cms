package store

import (
	"context"

	"kernpad/internal/model"
)

const contentSelect = `SELECT ` + contentCols + ` FROM kp_content c JOIN kp_users u ON u.id=c.author_id`

// AdjacentPosts returns the previous (older) and next (newer) published posts
// for a given post, using published_at ordering.
func (s *Store) AdjacentPosts(ctx context.Context, c *model.Content) (*model.Content, *model.Content) {
	if c == nil || c.Status != model.ContentPublished || c.PublishedAt == nil {
		return nil, nil
	}
	pub := FormatTime(*c.PublishedAt)
	prev, err := scanContent(s.DB.QueryRowContext(ctx, contentSelect+`
		WHERE c.type='post' AND c.status='published' AND c.deleted_at IS NULL
		  AND (c.published_at < ? OR (c.published_at = ? AND c.id < ?))
		ORDER BY c.published_at DESC, c.id DESC LIMIT 1`, pub, pub, c.ID))
	if err != nil {
		prev = nil
	} else {
		s.loadTaxonomies(ctx, prev)
	}
	next, err := scanContent(s.DB.QueryRowContext(ctx, contentSelect+`
		WHERE c.type='post' AND c.status='published' AND c.deleted_at IS NULL
		  AND (c.published_at > ? OR (c.published_at = ? AND c.id > ?))
		ORDER BY c.published_at ASC, c.id ASC LIMIT 1`, pub, pub, c.ID))
	if err != nil {
		next = nil
	} else {
		s.loadTaxonomies(ctx, next)
	}
	return prev, next
}

// PostsByAuthor lists published posts written by one user.
func (s *Store) PostsByAuthor(ctx context.Context, authorID string, page, size int) ([]*model.Content, int, error) {
	return s.ListContent(ctx, ContentFilter{Type: "post", Status: model.ContentPublished, AuthorID: authorID, Page: page, Size: size, Sort: "published"})
}

// PublishedPostsAll returns up to limit published posts, newest first.
func (s *Store) PublishedPostsAll(ctx context.Context, limit int) ([]*model.Content, error) {
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	rows, err := s.DB.QueryContext(ctx, contentSelect+`
		WHERE c.type='post' AND c.status='published' AND c.deleted_at IS NULL
		ORDER BY c.published_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Content
	for rows.Next() {
		c, err := scanContent(rows)
		if err != nil {
			continue
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// PublishedPagesAll returns published pages ordered for navigation.
func (s *Store) PublishedPagesAll(ctx context.Context) ([]*model.Content, error) {
	return s.Pages(ctx)
}
