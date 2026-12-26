package store

import (
	"context"
	"time"

	"kernpad/internal/model"
)

// ReportComment records one abuse report. Repeated reports from the same
// comment/IP are folded into the open report instead of piling up rows.
func (s *Store) ReportComment(ctx context.Context, commentID, reason, ipHash string) error {
	var n int
	q := s.DB.D.Rebind(`SELECT COUNT(*) FROM kp_comment_reports WHERE comment_id = ? AND ip_hash = ? AND status = 'open'`)
	if err := s.DB.QueryRowContext(ctx, q, commentID, ipHash).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, s.DB.D.Rebind(`INSERT INTO kp_comment_reports(id, comment_id, reason, status, ip_hash, created_at) VALUES(?,?,?, 'open', ?, ?)`),
		newID(), commentID, reason, ipHash, FormatTime(time.Now().UTC()))
	return err
}

// ListCommentReports returns reports with the underlying comment context.
func (s *Store) ListCommentReports(ctx context.Context, status string, page, size int) ([]model.CommentReport, int, error) {
	where, args := "", []any{}
	if status != "" && status != "all" {
		where = " WHERE r.status=?"
		args = append(args, status)
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, s.DB.D.Rebind(`SELECT COUNT(*) FROM kp_comment_reports r`+where), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	page, size = normalizePage(page, size, 20)
	rows, err := s.DB.QueryContext(ctx, s.DB.D.Rebind(`SELECT r.id, r.comment_id, r.reason, r.status, r.ip_hash, r.created_at,
		COALESCE(r.handled_at,''), COALESCE(r.handled_by,''),
		COALESCE(m.author,''), COALESCE(m.body,''), COALESCE(m.status,''), COALESCE(c.title,'')
		FROM kp_comment_reports r
		LEFT JOIN kp_comments m ON m.id=r.comment_id
		LEFT JOIN kp_content c ON c.id=m.content_id`+where+` ORDER BY r.created_at DESC LIMIT 200`), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []model.CommentReport{}
	for rows.Next() {
		var r model.CommentReport
		var created, handled string
		if err := rows.Scan(&r.ID, &r.CommentID, &r.Reason, &r.Status, &r.IPHash, &created, &handled, &r.HandledBy,
			&r.CommentAuthor, &r.CommentBody, &r.CommentStatus, &r.ContentTitle); err != nil {
			return nil, 0, err
		}
		r.CreatedAt = ParseTime(created)
		if handled != "" {
			t := ParseTime(handled)
			r.HandledAt = &t
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// ResolveCommentReport closes a report as dismissed or removed.
func (s *Store) ResolveCommentReport(ctx context.Context, id, status, by string) error {
	_, err := s.DB.ExecContext(ctx, s.DB.D.Rebind(`UPDATE kp_comment_reports SET status=?, handled_at=?, handled_by=? WHERE id=?`),
		status, FormatTime(time.Now().UTC()), by, id)
	return err
}

// OpenReportCount returns the number of open reports (dashboard badge).
func (s *Store) OpenReportCount(ctx context.Context) int {
	var n int
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_comment_reports WHERE status='open'`).Scan(&n)
	return n
}
