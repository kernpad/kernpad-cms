package store

import (
	"context"
	"strconv"
	"strings"

	"kernpad/internal/model"
)

// EnqueueMail stores an outgoing email for immediate or retried delivery.
func (s *Store) EnqueueMail(ctx context.Context, m *model.MailQueueItem) error {
	now := Now()
	if m.CreatedAt == "" {
		m.CreatedAt = now
	}
	if m.Status == "" {
		m.Status = "queued"
	}
	if m.NextAttemptAt == "" {
		m.NextAttemptAt = now
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_mail_queue(id,to_addr,subject,body_text,body_html,kind,status,attempts,last_error,next_attempt_at,created_at,sent_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.To, m.Subject, m.Text, m.HTML, m.Kind, m.Status, m.Attempts, m.LastError, m.NextAttemptAt, m.CreatedAt, m.SentAt)
	return err
}

func (s *Store) UpdateMailQueue(ctx context.Context, m *model.MailQueueItem) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_mail_queue SET status=?, attempts=?, last_error=?, next_attempt_at=?, sent_at=? WHERE id=?`,
		m.Status, m.Attempts, m.LastError, m.NextAttemptAt, m.SentAt, m.ID)
	return err
}

func (s *Store) ListMailQueue(ctx context.Context, limit int) ([]*model.MailQueueItem, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,to_addr,subject,body_text,body_html,kind,status,attempts,last_error,next_attempt_at,created_at,sent_at FROM kp_mail_queue ORDER BY created_at DESC LIMIT `+strconv.Itoa(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.MailQueueItem{}
	for rows.Next() {
		m := &model.MailQueueItem{}
		if err := rows.Scan(&m.ID, &m.To, &m.Subject, &m.Text, &m.HTML, &m.Kind, &m.Status, &m.Attempts, &m.LastError, &m.NextAttemptAt, &m.CreatedAt, &m.SentAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) DueMailQueue(ctx context.Context, limit int) ([]*model.MailQueueItem, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	now := Now()
	rows, err := s.DB.QueryContext(ctx, `SELECT id,to_addr,subject,body_text,body_html,kind,status,attempts,last_error,next_attempt_at,created_at,sent_at FROM kp_mail_queue WHERE status='queued' AND next_attempt_at<=? ORDER BY created_at ASC LIMIT `+strconv.Itoa(limit), now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.MailQueueItem{}
	for rows.Next() {
		m := &model.MailQueueItem{}
		if err := rows.Scan(&m.ID, &m.To, &m.Subject, &m.Text, &m.HTML, &m.Kind, &m.Status, &m.Attempts, &m.LastError, &m.NextAttemptAt, &m.CreatedAt, &m.SentAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) RetryMailQueue(ctx context.Context, id string) error {
	now := Now()
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_mail_queue SET status='queued', attempts=0, last_error='', next_attempt_at=? WHERE id=?`, now, id)
	return err
}

func (s *Store) DeleteMailQueue(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_mail_queue WHERE id=?`, id)
	return err
}

// MarkNewsletterBounced flags a subscriber address after a hard bounce.
func (s *Store) MarkNewsletterBounced(ctx context.Context, email string) error {
	now := Now()
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_newsletter_subs SET status='bounced', bounced_at=? WHERE email=?`, now, strings.ToLower(strings.TrimSpace(email)))
	return err
}

// BumpCacheEpoch advances the shared page-cache generation counter.
func (s *Store) BumpCacheEpoch(ctx context.Context) (int64, error) {
	cur, err := s.CacheEpoch(ctx)
	if err != nil {
		return 0, err
	}
	next := cur + 1
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_cache_epoch SET epoch=? WHERE id=1`, next)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO kp_cache_epoch(id, epoch) VALUES(1, ?)`, next); err != nil {
			return 0, err
		}
	}
	return next, nil
}

func (s *Store) CacheEpoch(ctx context.Context) (int64, error) {
	var ep int64
	err := s.DB.QueryRowContext(ctx, `SELECT epoch FROM kp_cache_epoch WHERE id=1`).Scan(&ep)
	return ep, err
}
