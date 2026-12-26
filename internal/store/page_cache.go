package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// SharedCacheEntry is one HTML page stored in kp_page_cache so multiple
// Kernpad instances can share the full-page cache.
type SharedCacheEntry struct {
	Key       string
	Body      []byte
	Headers   string
	ExpiresAt int64
	Epoch     int64
}

// GetSharedPage returns a cached page if it exists, is unexpired and belongs
// to the current cache epoch. Expired entries are removed lazily.
func (s *Store) GetSharedPage(ctx context.Context, key string, epoch int64, now time.Time) (*SharedCacheEntry, error) {
	var e SharedCacheEntry
	err := s.DB.QueryRowContext(ctx,
		`SELECT cache_key, body, headers, expires_at, epoch FROM kp_page_cache WHERE cache_key=?`, key).
		Scan(&e.Key, &e.Body, &e.Headers, &e.ExpiresAt, &e.Epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if e.ExpiresAt <= now.Unix() || e.Epoch != epoch {
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_page_cache WHERE cache_key=?`, key)
		return nil, nil
	}
	return &e, nil
}

// PutSharedPage upserts one page into kp_page_cache.
func (s *Store) PutSharedPage(ctx context.Context, key string, body []byte, headers string, expiresAt int64, epoch int64) error {
	now := time.Now().UTC().Format(time.RFC3339)
	var q string
	if s.DB.D.Driver == "mysql" {
		q = `INSERT INTO kp_page_cache (cache_key, body, headers, expires_at, epoch, created_at)
			VALUES (?,?,?,?,?,?) ON DUPLICATE KEY UPDATE body=VALUES(body), headers=VALUES(headers),
			expires_at=VALUES(expires_at), epoch=VALUES(epoch), created_at=VALUES(created_at)`
	} else {
		q = `INSERT INTO kp_page_cache (cache_key, body, headers, expires_at, epoch, created_at)
			VALUES (?,?,?,?,?,?) ON CONFLICT(cache_key) DO UPDATE SET body=excluded.body,
			headers=excluded.headers, expires_at=excluded.expires_at, epoch=excluded.epoch,
			created_at=excluded.created_at`
	}
	_, err := s.DB.ExecContext(ctx, q, key, body, headers, expiresAt, epoch, now)
	return err
}

// PurgeSharedPages removes all rows from kp_page_cache.
func (s *Store) PurgeSharedPages(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_page_cache`)
	return err
}

// CleanupSharedPages removes expired rows and returns how many were deleted.
func (s *Store) CleanupSharedPages(ctx context.Context, before int64) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM kp_page_cache WHERE expires_at <= ?`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SharedPageStats returns the number of unexpired rows and total body bytes.
func (s *Store) SharedPageStats(ctx context.Context, now int64) (count int, bytes int64, err error) {
	err = s.DB.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(LENGTH(body)), 0) FROM kp_page_cache WHERE expires_at > ?`, now).
		Scan(&count, &bytes)
	return count, bytes, err
}
