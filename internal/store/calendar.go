package store

import (
	"context"
	"time"
)

// CalendarItem is one entry on the editorial calendar.
type CalendarItem struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Slug      string    `json:"slug"`
	Type      string    `json:"type"`
	Status    string    `json:"status"`
	PublishAt time.Time `json:"publish_at"`
}

// Calendar returns contents whose published_at (or scheduled_at) falls inside
// [from, to). Drafts without either timestamp are excluded.
func (s *Store) Calendar(ctx context.Context, from, to time.Time) ([]CalendarItem, error) {
	q := `SELECT id, title, slug, type, status, COALESCE(published_at, scheduled_at) FROM kp_content
WHERE COALESCE(published_at, scheduled_at) IS NOT NULL
  AND COALESCE(published_at, scheduled_at) >= ? AND COALESCE(published_at, scheduled_at) < ?
ORDER BY COALESCE(published_at, scheduled_at)`
	rows, err := s.DB.QueryContext(ctx, q, from.UTC(), to.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CalendarItem{}
	for rows.Next() {
		var it CalendarItem
		var ts string
		if err := rows.Scan(&it.ID, &it.Title, &it.Slug, &it.Type, &it.Status, &ts); err != nil {
			return nil, err
		}
		it.PublishAt = ParseTime(ts)
		out = append(out, it)
	}
	return out, rows.Err()
}
