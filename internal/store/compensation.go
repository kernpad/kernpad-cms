package store

import (
	"context"
	"time"

	"kernpad/internal/ids"
)

// CompensationTask is a retryable side-effect job (remote replication, object
// storage cleanup, etc.) that is retried with exponential backoff until it
// succeeds or exhausts attempts.
type CompensationTask struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Payload       string `json:"payload"`
	Status        string `json:"status"`
	Attempts      int    `json:"attempts"`
	NextAttemptAt string `json:"next_attempt_at"`
	LastError     string `json:"last_error"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

const compensationMaxAttempts = 6

// EnqueueCompensation inserts a pending compensation task. Identical payloads
// for the same kind that are already pending are reused to avoid duplicates.
func (s *Store) EnqueueCompensation(ctx context.Context, kind, payload string) (string, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	var existing string
	err := s.DB.QueryRowContext(ctx,
		`SELECT id FROM kp_compensation WHERE kind = ? AND payload = ? AND status IN ('pending','running') LIMIT 1`,
		kind, payload).Scan(&existing)
	if err == nil && existing != "" {
		return existing, nil
	}
	id := ids.New()
	_, err = s.DB.ExecContext(ctx,
		`INSERT INTO kp_compensation (id, kind, payload, status, attempts, next_attempt_at, last_error, created_at, updated_at)
		 VALUES (?, ?, ?, 'pending', 0, ?, '', ?, ?)`,
		id, kind, payload, now, now, now)
	if err != nil {
		return "", err
	}
	return id, nil
}

// ClaimCompensation claims up to limit due compensation tasks. Stale running
// tasks (older than staleAfter) are reclaimed as well.
func (s *Store) ClaimCompensation(ctx context.Context, limit int, staleAfter time.Duration) ([]CompensationTask, error) {
	if limit <= 0 {
		limit = 10
	}
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	stale := now.Add(-staleAfter).Format(time.RFC3339)
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, kind, payload, status, attempts, next_attempt_at, last_error, created_at, updated_at
		 FROM kp_compensation
		 WHERE (status = 'pending' AND next_attempt_at <= ?) OR (status = 'running' AND updated_at <= ?)
		 ORDER BY next_attempt_at ASC LIMIT ?`,
		nowStr, stale, limit)
	if err != nil {
		return nil, err
	}
	candidates := []CompensationTask{}
	for rows.Next() {
		var t CompensationTask
		if err := rows.Scan(&t.ID, &t.Kind, &t.Payload, &t.Status, &t.Attempts, &t.NextAttemptAt, &t.LastError, &t.CreatedAt, &t.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	claimed := make([]CompensationTask, 0, len(candidates))
	for _, t := range candidates {
		res, err := s.DB.ExecContext(ctx,
			`UPDATE kp_compensation SET status = 'running', updated_at = ? WHERE id = ? AND (status = 'pending' OR (status = 'running' AND updated_at <= ?))`,
			nowStr, t.ID, stale)
		if err != nil {
			return claimed, err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			t.Status = "running"
			t.UpdatedAt = nowStr
			claimed = append(claimed, t)
		}
	}
	return claimed, nil
}

// FinishCompensation marks a task done or schedules a retry / final failure.
func (s *Store) FinishCompensation(ctx context.Context, id string, runErr error) error {
	now := time.Now().UTC()
	if runErr == nil {
		_, err := s.DB.ExecContext(ctx,
			`UPDATE kp_compensation SET status = 'done', updated_at = ?, last_error = '' WHERE id = ?`,
			now.Format(time.RFC3339), id)
		return err
	}
	var attempts int
	if err := s.DB.QueryRowContext(ctx, `SELECT attempts FROM kp_compensation WHERE id = ?`, id).Scan(&attempts); err != nil {
		return err
	}
	attempts++
	if attempts >= compensationMaxAttempts {
		_, err := s.DB.ExecContext(ctx,
			`UPDATE kp_compensation SET status = 'failed', attempts = ?, updated_at = ?, last_error = ? WHERE id = ?`,
			attempts, now.Format(time.RFC3339), runErr.Error(), id)
		return err
	}
	delay := time.Minute
	for i := 1; i < attempts; i++ {
		delay *= 2
		if delay > 6*time.Hour {
			delay = 6 * time.Hour
			break
		}
	}
	next := now.Add(delay).Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx,
		`UPDATE kp_compensation SET status = 'pending', attempts = ?, next_attempt_at = ?, updated_at = ?, last_error = ? WHERE id = ?`,
		attempts, next, now.Format(time.RFC3339), runErr.Error(), id)
	return err
}

// ListCompensation returns tasks ordered newest first, optionally by status.
func (s *Store) ListCompensation(ctx context.Context, status string, limit int) ([]CompensationTask, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	q := `SELECT id, kind, payload, status, attempts, next_attempt_at, last_error, created_at, updated_at FROM kp_compensation`
	args := []any{}
	if status != "" {
		q += ` WHERE status = ?`
		args = append(args, status)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CompensationTask{}
	for rows.Next() {
		var t CompensationTask
		if err := rows.Scan(&t.ID, &t.Kind, &t.Payload, &t.Status, &t.Attempts, &t.NextAttemptAt, &t.LastError, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RetryCompensation resets a failed or done task to pending immediately.
func (s *Store) RetryCompensation(ctx context.Context, id string) (bool, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.DB.ExecContext(ctx,
		`UPDATE kp_compensation SET status = 'pending', attempts = 0, next_attempt_at = ?, updated_at = ?, last_error = '' WHERE id = ?`,
		now, now, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteCompensation removes a task.
func (s *Store) DeleteCompensation(ctx context.Context, id string) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM kp_compensation WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// CompensationCounts returns counts grouped by status.
func (s *Store) CompensationCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM kp_compensation GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}
