package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"kernpad/internal/model"
)

// ErrJobNotFound is returned when an id does not exist.
var ErrJobNotFound = errors.New("job not found")

// JobByID loads one job row.
func (s *Store) JobByID(ctx context.Context, id string) (*model.Job, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id,kind,payload,status,run_at,attempts,COALESCE(last_error,'') AS last_error,created_at,updated_at
		FROM kp_jobs WHERE id=?`, id)
	var j model.Job
	var runAt, created, updated string
	if err := row.Scan(&j.ID, &j.Kind, &j.Payload, &j.Status, &runAt, &j.Attempts, &j.LastError, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrJobNotFound
		}
		return nil, err
	}
	j.RunAt, j.CreatedAt, j.UpdatedAt = ParseTime(runAt), ParseTime(created), ParseTime(updated)
	return &j, nil
}

// CreateJob inserts a job in pending state with a JSON payload.
func (s *Store) CreateJob(ctx context.Context, kind string, payload any, runAt time.Time) (*model.Job, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	id, err := s.Enqueue(ctx, kind, json.RawMessage(raw), runAt)
	if err != nil {
		return nil, err
	}
	return s.JobByID(ctx, id)
}

// RecordFinishedJob inserts an already-finished job row (for runs that are
// executed outside the worker, e.g. the async plugin auto-update).
func (s *Store) RecordFinishedJob(ctx context.Context, kind string, payload any, status, lastError string, runAt time.Time) (*model.Job, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	id := newID()
	now := time.Now()
	if runAt.IsZero() {
		runAt = now
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO kp_jobs (id,kind,payload,status,run_at,attempts,last_error,created_at,updated_at)
		VALUES (?,?,?,?,?,0,?,?,?)`, id, kind, json.RawMessage(raw), status, FormatTime(runAt), lastError, FormatTime(now), FormatTime(now)); err != nil {
		return nil, err
	}
	return s.JobByID(ctx, id)
}

// RunJobNow makes a pending/failed/done job due immediately.
func (s *Store) RunJobNow(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_jobs SET status='pending', run_at=?, last_error='' WHERE id=? AND status<>'running'`, Now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrJobNotFound
	}
	return nil
}

// DeleteJob removes a job that is not currently executing.
func (s *Store) DeleteJob(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM kp_jobs WHERE id=? AND status<>'running'`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrJobNotFound
	}
	return nil
}

// CancelJob cancels a queued job. Running jobs keep running; the API reports a
// conflict in that case.
func (s *Store) CancelJob(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_jobs SET status='failed', last_error='已取消', updated_at=? WHERE id=? AND status='pending'`, Now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrJobNotFound
	}
	return nil
}

// RebuildSearchIndex clears and repopulates the portable token index. FTS5
// tables keep themselves in sync through triggers, so only the fallback index
// needs a manual pass.
func (s *Store) RebuildSearchIndex(ctx context.Context) (int, error) {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM kp_search_index`); err != nil {
		return 0, err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM kp_search_tokens`); err != nil {
		return 0, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, type, title, excerpt, content_raw FROM kp_content
		WHERE status='published' AND deleted_at IS NULL`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type doc struct{ id, typ, title, excerpt, body string }
	var docs []doc
	for rows.Next() {
		var d doc
		if err := rows.Scan(&d.id, &d.typ, &d.title, &d.excerpt, &d.body); err != nil {
			return 0, err
		}
		docs = append(docs, d)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	upsert := s.DB.D.Upsert("kp_search_index", []string{"content_id", "type", "tokens"}, []string{"content_id"}, []string{"tokens", "type"})
	for _, d := range docs {
		tokens := s.searchTokens(ctx, d.title+" "+d.title+" "+d.excerpt+" "+d.body)
		if _, err := s.DB.ExecContext(ctx, upsert, d.id, d.typ, " "+strings.Join(tokens, " ")+" "); err != nil {
			return 0, err
		}
		if err := insertSearchTokenRows(ctx, s.DB, d.id, tokens); err != nil {
			return 0, err
		}
	}
	return len(docs), nil
}
