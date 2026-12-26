package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// ReviewStepRecord is one configured approval stage snapshot.
type ReviewStepRecord struct {
	Name        string   `json:"name"`
	ApproverIDs []string `json:"approver_ids"`
	Roles       []string `json:"roles"`
	SLAHours    int      `json:"sla_hours"`
}

// ReviewHistoryEntry records one approve/reject/submit action on a workflow.
type ReviewHistoryEntry struct {
	Step     int    `json:"step"`
	Name     string `json:"name"`
	Action   string `json:"action"`
	UserID   string `json:"user_id,omitempty"`
	UserName string `json:"user_name,omitempty"`
	Note     string `json:"note,omitempty"`
	At       string `json:"at"`
}

// SetReview marks a piece of content as waiting for editorial approval.
func (s *Store) SetReview(ctx context.Context, contentID, userID, note string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	q := (`INSERT INTO kp_reviews (content_id, requested_by, requested_at, note,
		current_step, total_steps, step_name, assigned_to, roles, deadline_at, history, updated_at)
		VALUES (?, ?, ?, ?, 0, 1, '', '', '', '', '[]', ?)
		ON CONFLICT(content_id) DO UPDATE SET requested_by=excluded.requested_by,
		requested_at=excluded.requested_at, note=excluded.note,
		current_step=0, total_steps=1, step_name='', assigned_to='', roles='',
		deadline_at='', history='[]', updated_at=excluded.updated_at`)
	_, err := s.DB.ExecContext(ctx, q, contentID, userID, now, note, now)
	return err
}

// SetReviewWorkflow creates/replaces a review with a multi-stage workflow.
func (s *Store) SetReviewWorkflow(ctx context.Context, contentID, userID, note string, steps []ReviewStepRecord, defaultSLAHours int, history []ReviewHistoryEntry) error {
	now := time.Now()
	if len(steps) == 0 {
		return s.SetReview(ctx, contentID, userID, note)
	}
	first := steps[0]
	sla := first.SLAHours
	if sla <= 0 {
		sla = defaultSLAHours
	}
	deadline := ""
	if sla > 0 {
		deadline = now.Add(time.Duration(sla) * time.Hour).UTC().Format(time.RFC3339)
	}
	hist := history
	if hist == nil {
		hist = []ReviewHistoryEntry{}
	}
	if len(hist) == 0 {
		hist = append(hist, ReviewHistoryEntry{Step: 0, Name: first.Name, Action: "submitted", UserID: userID, Note: note, At: now.UTC().Format(time.RFC3339)})
	}
	rawHist, _ := json.Marshal(hist)
	assigned := strings.Join(first.ApproverIDs, ",")
	roles := strings.Join(first.Roles, ",")
	q := (`INSERT INTO kp_reviews (content_id, requested_by, requested_at, note,
		current_step, total_steps, step_name, assigned_to, roles, deadline_at, history, updated_at)
		VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(content_id) DO UPDATE SET requested_by=excluded.requested_by,
		requested_at=excluded.requested_at, note=excluded.note,
		current_step=0, total_steps=excluded.total_steps, step_name=excluded.step_name,
		assigned_to=excluded.assigned_to, roles=excluded.roles, deadline_at=excluded.deadline_at,
		history=excluded.history, updated_at=excluded.updated_at`)
	_, err := s.DB.ExecContext(ctx, q, contentID, userID, now.UTC().Format(time.RFC3339), note,
		len(steps), first.Name, assigned, roles, deadline, string(rawHist), now.UTC().Format(time.RFC3339))
	return err
}

// UpdateReviewStage advances/changes the current review stage metadata.
func (s *Store) UpdateReviewStage(ctx context.Context, contentID string, step int, stepName, assigned, roles, deadline, history string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_reviews SET current_step=?, step_name=?, assigned_to=?, roles=?, deadline_at=?, history=?, updated_at=? WHERE content_id=?`,
		step, stepName, assigned, roles, deadline, history, time.Now().UTC().Format(time.RFC3339), contentID)
	return err
}

// HasReview reports whether content is queued for review.
func (s *Store) HasReview(ctx context.Context, contentID string) bool {
	var n int
	q := (`SELECT COUNT(*) FROM kp_reviews WHERE content_id=?`)
	if err := s.DB.QueryRowContext(ctx, q, contentID).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

// ClearReview removes content from the review queue.
func (s *Store) ClearReview(ctx context.Context, contentID string) error {
	q := (`DELETE FROM kp_reviews WHERE content_id=?`)
	_, err := s.DB.ExecContext(ctx, q, contentID)
	return err
}

// PendingReviewIDs returns the subset of ids currently queued for review.
func (s *Store) PendingReviewIDs(ctx context.Context, ids []string) map[string]bool {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out
	}
	q := (`SELECT content_id FROM kp_reviews WHERE content_id IN (` + reviewPlaceholders(len(ids)) + `)`)
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

// ReviewItem is one entry in the editorial review queue, enriched with the
// content title and both user display names for the admin list.
type ReviewItem struct {
	ContentID       string `json:"content_id"`
	Title           string `json:"title"`
	Slug            string `json:"slug"`
	Type            string `json:"type"`
	Status          string `json:"status"`
	AuthorID        string `json:"author_id"`
	AuthorName      string `json:"author_name"`
	RequestedBy     string `json:"requested_by"`
	RequestedByName string `json:"requested_by_name"`
	RequestedAt     string `json:"requested_at"`
	Note            string `json:"note"`
	CurrentStep     int    `json:"current_step"`
	TotalSteps      int    `json:"total_steps"`
	StepName        string `json:"step_name"`
	AssignedTo      string `json:"assigned_to"`
	Roles           string `json:"roles"`
	DeadlineAt      string `json:"deadline_at"`
	History         string `json:"history"`
	UpdatedAt       string `json:"updated_at"`
	Overdue         bool   `json:"overdue,omitempty"`
}

// ReviewAuthor is one author with pending items, used by the queue filter.
type ReviewAuthor struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// ListReviews returns the pending review queue ordered by request time,
// newest first, together with the total number of queued items. q matches the
// content title; authorID narrows to one author; typeFilter narrows post/page;
// overdueHours > 0 keeps only items waiting longer than that.
func (s *Store) ListReviews(ctx context.Context, limit, offset int, q, authorID, typeFilter string, overdueHours int) ([]ReviewItem, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where := []string{"1=1"}
	args := []any{}
	if q = strings.TrimSpace(q); q != "" {
		where = append(where, "c.title LIKE ?")
		args = append(args, "%"+q+"%")
	}
	if authorID != "" {
		where = append(where, "c.author_id = ?")
		args = append(args, authorID)
	}
	if typeFilter == "post" || typeFilter == "page" {
		where = append(where, "c.type = ?")
		args = append(args, typeFilter)
	}
	if overdueHours > 0 {
		cutoff := time.Now().UTC().Add(-time.Duration(overdueHours) * time.Hour).Format(time.RFC3339)
		where = append(where, "r.requested_at < ?")
		args = append(args, cutoff)
	}
	cond := strings.Join(where, " AND ")
	var total int
	countQ := `SELECT COUNT(*) FROM kp_reviews r JOIN kp_content c ON c.id = r.content_id WHERE ` + cond
	if err := s.DB.QueryRowContext(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	sel := `SELECT r.content_id, c.title, c.slug, c.type, c.status, c.author_id,
		COALESCE(NULLIF(a.display_name, ''), a.username, ''), r.requested_by, COALESCE(NULLIF(u.display_name, ''), u.username, ''), r.requested_at, r.note,
		r.current_step, r.total_steps, r.step_name, r.assigned_to, r.roles, r.deadline_at, r.history, r.updated_at
		FROM kp_reviews r
		JOIN kp_content c ON c.id = r.content_id
		LEFT JOIN kp_users u ON u.id = r.requested_by
		LEFT JOIN kp_users a ON a.id = c.author_id
		WHERE ` + cond + `
		ORDER BY r.requested_at DESC LIMIT ? OFFSET ?`
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.DB.QueryContext(ctx, sel, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []ReviewItem{}
	for rows.Next() {
		var it ReviewItem
		if err := rows.Scan(&it.ContentID, &it.Title, &it.Slug, &it.Type, &it.Status,
			&it.AuthorID, &it.AuthorName, &it.RequestedBy, &it.RequestedByName,
			&it.RequestedAt, &it.Note, &it.CurrentStep, &it.TotalSteps, &it.StepName,
			&it.AssignedTo, &it.Roles, &it.DeadlineAt, &it.History, &it.UpdatedAt); err != nil {
			return nil, 0, err
		}
		if it.DeadlineAt != "" {
			if t, perr := time.Parse(time.RFC3339, it.DeadlineAt); perr == nil && t.Before(time.Now()) {
				it.Overdue = true
			}
		}
		items = append(items, it)
	}
	return items, total, rows.Err()
}

// ReviewByContentID returns the review workflow row for one content item.
func (s *Store) ReviewByContentID(ctx context.Context, contentID string) (*ReviewItem, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT r.content_id, c.title, c.slug, c.type, c.status, c.author_id,
		COALESCE(NULLIF(a.display_name, ''), a.username, ''), r.requested_by, COALESCE(NULLIF(u.display_name, ''), u.username, ''), r.requested_at, r.note,
		r.current_step, r.total_steps, r.step_name, r.assigned_to, r.roles, r.deadline_at, r.history, r.updated_at
		FROM kp_reviews r JOIN kp_content c ON c.id = r.content_id
		LEFT JOIN kp_users u ON u.id = r.requested_by
		LEFT JOIN kp_users a ON a.id = c.author_id WHERE r.content_id=?`, contentID)
	var it ReviewItem
	err := row.Scan(&it.ContentID, &it.Title, &it.Slug, &it.Type, &it.Status,
		&it.AuthorID, &it.AuthorName, &it.RequestedBy, &it.RequestedByName,
		&it.RequestedAt, &it.Note, &it.CurrentStep, &it.TotalSteps, &it.StepName,
		&it.AssignedTo, &it.Roles, &it.DeadlineAt, &it.History, &it.UpdatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if it.DeadlineAt != "" {
		if t, perr := time.Parse(time.RFC3339, it.DeadlineAt); perr == nil && t.Before(time.Now()) {
			it.Overdue = true
		}
	}
	return &it, nil
}

// ReviewAuthors lists authors that currently have items in the review queue.
func (s *Store) ReviewAuthors(ctx context.Context) ([]ReviewAuthor, error) {
	q := `SELECT c.author_id, COALESCE(NULLIF(a.display_name, ''), a.username, ''), COUNT(*)
		FROM kp_reviews r JOIN kp_content c ON c.id = r.content_id
		LEFT JOIN kp_users a ON a.id = c.author_id
		WHERE c.author_id <> ''
		GROUP BY c.author_id, a.display_name, a.username
		ORDER BY COUNT(*) DESC LIMIT 100`
	rows, err := s.DB.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReviewAuthor{}
	for rows.Next() {
		var a ReviewAuthor
		if err := rows.Scan(&a.ID, &a.Name, &a.Count); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// OverdueReviews returns up to 200 items waiting longer than hours.
func (s *Store) OverdueReviews(ctx context.Context, hours int) ([]ReviewItem, error) {
	items, _, err := s.ListReviews(ctx, 200, 0, "", "", "", hours)
	return items, err
}

func reviewPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	buf := make([]byte, 0, n*2)
	for i := 0; i < n; i++ {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, '?')
	}
	return string(buf)
}
