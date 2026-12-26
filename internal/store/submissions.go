package store

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"

	"kernpad/internal/model"
)

// ---- reader submissions ----

// Submission is a reader-contributed draft awaiting editorial review.
type Submission struct {
	ID          string    `json:"id"`
	ReaderID    string    `json:"reader_id"`
	ReaderEmail string    `json:"reader_email"`
	ReaderName  string    `json:"reader_name"`
	Title       string    `json:"title"`
	ContentRaw  string    `json:"content_raw"`
	Status      string    `json:"status"`
	Note        string    `json:"note"`
	ContentID   string    `json:"content_id"`
	ReviewedBy  string    `json:"reviewed_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

const submissionCols = `id,reader_id,reader_email,reader_name,title,content_raw,status,note,content_id,reviewed_by,created_at,updated_at`

func scanSubmission(row interface{ Scan(...any) error }) (*Submission, error) {
	var s Submission
	var created, updated any
	if err := row.Scan(&s.ID, &s.ReaderID, &s.ReaderEmail, &s.ReaderName, &s.Title, &s.ContentRaw,
		&s.Status, &s.Note, &s.ContentID, &s.ReviewedBy, &created, &updated); err != nil {
		return nil, err
	}
	s.CreatedAt = ParseTime(strAny(created))
	s.UpdatedAt = ParseTime(strAny(updated))
	return &s, nil
}

// CreateSubmission stores a new pending reader submission.
func (s *Store) CreateSubmission(ctx context.Context, sub *Submission) error {
	if sub.ID == "" {
		sub.ID = newID()
	}
	now := Now()
	if sub.Status == "" {
		sub.Status = "pending"
	}
	sub.CreatedAt = ParseTime(now)
	sub.UpdatedAt = sub.CreatedAt
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_reader_submissions(`+submissionCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		sub.ID, sub.ReaderID, sub.ReaderEmail, sub.ReaderName, sub.Title, sub.ContentRaw, sub.Status, sub.Note, sub.ContentID, sub.ReviewedBy, now, now)
	return err
}

// ListSubmissions returns submissions filtered by status (empty = all) newest first.
func (s *Store) ListSubmissions(ctx context.Context, status string, limit, offset int) ([]*Submission, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where := "1=1"
	args := []any{}
	if status != "" {
		where = "status=?"
		args = append(args, status)
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_reader_submissions WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT ` + submissionCols + ` FROM kp_reader_submissions WHERE ` + where + ` ORDER BY created_at DESC LIMIT ? OFFSET ?`
	rows, err := s.DB.QueryContext(ctx, q, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []*Submission{}
	for rows.Next() {
		sub, err := scanSubmission(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, sub)
	}
	return out, total, rows.Err()
}

// SubmissionsByReader lists a reader's own submissions.
func (s *Store) SubmissionsByReader(ctx context.Context, readerID string) ([]*Submission, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+submissionCols+` FROM kp_reader_submissions WHERE reader_id=? ORDER BY created_at DESC`, readerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Submission{}
	for rows.Next() {
		sub, err := scanSubmission(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// SubmissionByID fetches one submission.
func (s *Store) SubmissionByID(ctx context.Context, id string) (*Submission, error) {
	return scanSubmission(s.DB.QueryRowContext(ctx, `SELECT `+submissionCols+` FROM kp_reader_submissions WHERE id=?`, id))
}

// ReviewSubmission updates status/note/reviewer/content link.
func (s *Store) ReviewSubmission(ctx context.Context, id, status, note, reviewer, contentID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_reader_submissions SET status=?, note=?, reviewed_by=?, content_id=?, updated_at=? WHERE id=?`,
		status, note, reviewer, contentID, Now(), id)
	return err
}

// CountPendingSubmissions counts a reader's pending submissions.
func (s *Store) CountPendingSubmissions(ctx context.Context, readerID string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_reader_submissions WHERE reader_id=? AND status='pending'`, readerID).Scan(&n)
	return n, err
}

// CountUsersByRole counts admin users holding a role (used before deleting a custom role).
func (s *Store) CountUsersByRole(ctx context.Context, role string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_users WHERE role=?`, role).Scan(&n)
	return n, err
}

// ---- duplicate detection ----

// DupMatch is a similar existing content item.
type DupMatch struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Slug  string  `json:"slug"`
	Type  string  `json:"type"`
	Score float64 `json:"score"`
}

func shingles(text string) map[string]bool {
	runes := make([]rune, 0, len(text))
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			runes = append(runes, r)
		}
	}
	out := map[string]bool{}
	if len(runes) < 2 {
		if len(runes) == 1 {
			out[string(runes)] = true
		}
		return out
	}
	for i := 0; i+1 < len(runes); i++ {
		out[string(runes[i:i+2])] = true
	}
	return out
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// SimilarContents compares title+body against existing non-trash content and
// returns the most similar items above a similarity threshold.
func (s *Store) SimilarContents(ctx context.Context, excludeID, title, body string, limit int) ([]DupMatch, error) {
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	t := strings.TrimSpace(title)
	b := strings.TrimSpace(body)
	if t == "" && b == "" {
		return []DupMatch{}, nil
	}
	titleSet := shingles(t)
	bodySet := shingles(b)
	rows, err := s.DB.QueryContext(ctx, `SELECT id,type,slug,title,content_raw FROM kp_content WHERE status<>'trash' AND deleted_at IS NULL ORDER BY updated_at DESC LIMIT 600`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DupMatch{}
	for rows.Next() {
		var id, typ, slug, ti, raw string
		if err := rows.Scan(&id, &typ, &slug, &ti, &raw); err != nil {
			continue
		}
		if id == excludeID {
			continue
		}
		ts := jaccard(titleSet, shingles(ti))
		bs := jaccard(bodySet, shingles(raw))
		score := 0.6*ts + 0.4*bs
		if t != "" && strings.EqualFold(strings.TrimSpace(ti), t) {
			score = 1
		}
		if b == "" {
			score = ts
		}
		if score >= 0.45 {
			out = append(out, DupMatch{ID: id, Title: ti, Slug: slug, Type: typ, Score: float64(int(score*100+0.5)) / 100})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ---- reader privacy export / deletion ----

// ReaderExport bundles every record tied to a reader account.
type ReaderExport struct {
	Profile       *model.Reader    `json:"profile"`
	Comments      []map[string]any `json:"comments"`
	CommentSubs   []map[string]any `json:"comment_subscriptions"`
	Newsletter    []map[string]any `json:"newsletter"`
	Submissions   []*Submission    `json:"submissions"`
	SiteGenerated string           `json:"exported_at"`
}

// ExportReaderData collects a reader's personal data by reader id and email.
func (s *Store) ExportReaderData(ctx context.Context, rd *model.Reader) (*ReaderExport, error) {
	exp := &ReaderExport{Profile: rd, Comments: []map[string]any{}, CommentSubs: []map[string]any{}, Newsletter: []map[string]any{}, SiteGenerated: nowISO()}
	email := strings.ToLower(strings.TrimSpace(rd.Email))

	if rows, err := s.DB.QueryContext(ctx, `SELECT c.id,c.content_id,COALESCE(k.title,''),c.author,c.body,c.status,c.created_at
		FROM kp_comments c LEFT JOIN kp_content k ON k.id=c.content_id WHERE lower(c.email)=? ORDER BY c.created_at`, email); err == nil {
		for rows.Next() {
			var id, cid, title, author, body, status, created any
			if rows.Scan(&id, &cid, &title, &author, &body, &status, &created) == nil {
				exp.Comments = append(exp.Comments, map[string]any{"id": strAny(id), "content_id": strAny(cid), "content_title": strAny(title), "author": strAny(author), "body": strAny(body), "status": strAny(status), "created_at": strAny(created)})
			}
		}
		_ = rows.Close()
	}
	if rows2, err := s.DB.QueryContext(ctx, `SELECT content_id,created_at FROM kp_comment_subs WHERE lower(email)=?`, email); err == nil {
		for rows2.Next() {
			var cid, created any
			if rows2.Scan(&cid, &created) == nil {
				exp.CommentSubs = append(exp.CommentSubs, map[string]any{"content_id": strAny(cid), "created_at": strAny(created)})
			}
		}
		_ = rows2.Close()
	}
	if rows3, err := s.DB.QueryContext(ctx, `SELECT email,status,created_at,confirmed_at FROM kp_newsletter_subs WHERE lower(email)=?`, email); err == nil {
		for rows3.Next() {
			var em, st, created, confirmed any
			if rows3.Scan(&em, &st, &created, &confirmed) == nil {
				exp.Newsletter = append(exp.Newsletter, map[string]any{"email": strAny(em), "status": strAny(st), "created_at": strAny(created), "confirmed_at": strAny(confirmed)})
			}
		}
		_ = rows3.Close()
	}
	if subs, err := s.SubmissionsByReader(ctx, rd.ID); err == nil {
		exp.Submissions = subs
	}
	return exp, nil
}

func nowISO() string { return time.Now().UTC().Format(time.RFC3339) }

// DeleteReaderAccount anonymises comments and removes account-linked rows.
// Returns the number of anonymised comments.
func (s *Store) DeleteReaderAccount(ctx context.Context, rd *model.Reader) (int, error) {
	email := strings.ToLower(strings.TrimSpace(rd.Email))
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE kp_comments SET author='已注销读者', email='' WHERE lower(email)=?`, email)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	stmts := []struct {
		q    string
		args []any
	}{
		{`DELETE FROM kp_comment_subs WHERE lower(email)=?`, []any{email}},
		{`DELETE FROM kp_newsletter_subs WHERE lower(email)=?`, []any{email}},
		{`DELETE FROM kp_magic_links WHERE lower(email)=?`, []any{email}},
		{`DELETE FROM kp_oauth_identities WHERE user_id=? OR lower(email)=?`, []any{rd.ID, email}},
		{`DELETE FROM kp_reader_sessions WHERE reader_id=?`, []any{rd.ID}},
		{`DELETE FROM kp_reader_submissions WHERE reader_id=?`, []any{rd.ID}},
		{`DELETE FROM kp_readers WHERE id=?`, []any{rd.ID}},
	}
	for _, st := range stmts {
		if _, err := tx.ExecContext(ctx, st.q, st.args...); err != nil {
			return int(n), err
		}
	}
	if err := tx.Commit(); err != nil {
		return int(n), err
	}
	return int(n), nil
}
