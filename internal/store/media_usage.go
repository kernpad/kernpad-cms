package store

import (
	"context"
	"time"
)

// MediaBytesSince sums the stored size of a user's uploads after a point in
// time. It is used to enforce the optional per-account daily upload quota.
func (s *Store) MediaBytesSince(ctx context.Context, userID string, since time.Time) (int64, error) {
	var total int64
	err := s.DB.QueryRowContext(ctx, "SELECT COALESCE(SUM(size),0) FROM kp_media WHERE created_by=? AND created_at>=?", userID, since).Scan(&total)
	return total, err
}
