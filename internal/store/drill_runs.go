package store

import (
	"context"
	"strings"
)

// DrillRun records one restore drill / backup verification run.
type DrillRun struct {
	ID            string `json:"id"`
	TriggerSource string `json:"trigger_source"`
	Status        string `json:"status"`
	Backup        string `json:"backup"`
	Summary       string `json:"summary"`
	Error         string `json:"error,omitempty"`
	DurationMs    int64  `json:"duration_ms"`
	CreatedAt     string `json:"created_at"`
}

func (s *Store) AddDrillRun(ctx context.Context, run *DrillRun) error {
	if run.CreatedAt == "" {
		run.CreatedAt = Now()
	}
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO kp_drill_runs (id, trigger_source, status, backup, summary, error, duration_ms, created_at) VALUES (?,?,?,?,?,?,?,?)`,
		run.ID, run.TriggerSource, run.Status, run.Backup, run.Summary, run.Error, run.DurationMs, run.CreatedAt)
	return err
}

func (s *Store) ListDrillRuns(ctx context.Context, limit int) ([]DrillRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, trigger_source, status, backup, summary, error, duration_ms, created_at FROM kp_drill_runs ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DrillRun, 0, limit)
	for rows.Next() {
		var r DrillRun
		if err := rows.Scan(&r.ID, &r.TriggerSource, &r.Status, &r.Backup, &r.Summary, &r.Error, &r.DurationMs, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RecordDrillRun stores a lightweight drill history entry for backup
// verification that is triggered from API or scheduled workers.
func (s *Store) RecordDrillRun(ctx context.Context, trigger, status, backup, summary, errMsg string, durationMs int64, id string) {
	if strings.TrimSpace(id) == "" {
		id = Now()
	}
	_ = s.AddDrillRun(ctx, &DrillRun{
		ID: id, TriggerSource: trigger, Status: status, Backup: backup,
		Summary: summary, Error: errMsg, DurationMs: durationMs, CreatedAt: Now(),
	})
}
