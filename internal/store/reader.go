package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"kernpad/internal/model"
)

// ---- readers / members ----

func (s *Store) CreateReader(ctx context.Context, email, name, hash string) (*model.Reader, error) {
	r := &model.Reader{ID: newID(), Email: strings.ToLower(strings.TrimSpace(email)), Name: name, PasswordHash: hash, Plan: "free", Status: "active"}
	now := Now()
	r.CreatedAt, r.UpdatedAt = ParseTime(now), ParseTime(now)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_readers(id,email,name,password_hash,plan,status,email_verified,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		r.ID, r.Email, r.Name, r.PasswordHash, r.Plan, r.Status, 0, now, now)
	if err != nil {
		return nil, err
	}
	return r, nil
}

const readerCols = `id,email,name,password_hash,plan,plan_expires_at,status,email_verified,created_at,updated_at`

func scanReader(row interface{ Scan(...any) error }) (*model.Reader, error) {
	var r model.Reader
	var exp, verified, created, updated any
	if err := row.Scan(&r.ID, &r.Email, &r.Name, &r.PasswordHash, &r.Plan, &exp, &r.Status, &verified, &created, &updated); err != nil {
		return nil, err
	}
	r.PlanExpires = timePtr(exp)
	vs := strAny(verified)
	r.EmailVerified = vs == "1" || vs == "true"
	r.CreatedAt = ParseTime(strAny(created))
	r.UpdatedAt = ParseTime(strAny(updated))
	return &r, nil
}

func strAny(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case time.Time:
		return x.UTC().Format("2006-01-02T15:04:05Z")
	case int64:
		if x == 1 {
			return "1"
		}
		if x == 0 {
			return "0"
		}
	case bool:
		if x {
			return "1"
		}
		return "0"
	}
	return ""
}

func timePtr(v any) *time.Time {
	s := strAny(v)
	if s == "" {
		return nil
	}
	t := ParseTime(s)
	return &t
}

func (s *Store) ReaderByEmail(ctx context.Context, email string) (*model.Reader, error) {
	return scanReader(s.DB.QueryRowContext(ctx, `SELECT `+readerCols+` FROM kp_readers WHERE email=?`, strings.ToLower(strings.TrimSpace(email))))
}

func (s *Store) ReaderByID(ctx context.Context, id string) (*model.Reader, error) {
	return scanReader(s.DB.QueryRowContext(ctx, `SELECT `+readerCols+` FROM kp_readers WHERE id=?`, id))
}

func (s *Store) ReaderBySession(ctx context.Context, tokenHash string) (*model.Reader, error) {
	var rid, exp any
	err := s.DB.QueryRowContext(ctx, `SELECT reader_id, expires_at FROM kp_reader_sessions WHERE token_hash=?`, tokenHash).Scan(&rid, &exp)
	if err != nil {
		return nil, err
	}
	if ParseTime(strAny(exp)).Before(time.Now()) {
		return nil, ErrNotFound
	}
	return s.ReaderByID(ctx, strAny(rid))
}

func (s *Store) CreateReaderSession(ctx context.Context, tokenHash, readerID string, ttl time.Duration) error {
	now := Now()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_reader_sessions(id,reader_id,token_hash,expires_at,created_at) VALUES(?,?,?,?,?)`,
		newID(), readerID, tokenHash, time.Now().Add(ttl).UTC().Format(time.RFC3339), now)
	return err
}

func (s *Store) DeleteReaderSession(ctx context.Context, tokenHash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_reader_sessions WHERE token_hash=?`, tokenHash)
	return err
}

// MarkReaderVerified flags a reader email as confirmed.
func (s *Store) MarkReaderVerified(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_readers SET email_verified=1, updated_at=? WHERE id=?`, Now(), id)
	return err
}

func (s *Store) SetReaderPlan(ctx context.Context, id, plan string, expires *time.Time) error {
	var exp any
	if expires != nil {
		exp = expires.UTC().Format(time.RFC3339)
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_readers SET plan=?, plan_expires_at=?, updated_at=? WHERE id=?`, plan, exp, Now(), id)
	return err
}

func (s *Store) ListReaders(ctx context.Context) ([]*model.Reader, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+readerCols+` FROM kp_readers ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Reader
	for rows.Next() {
		r, err := scanReader(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- magic links & oauth states ----

func (s *Store) CreateMagicLink(ctx context.Context, email, tokenHash string, ttl time.Duration) error {
	now := Now()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_magic_links(id,user_id,email,token_hash,expires_at,used_at,created_at) VALUES(?,?,?,?,?,NULL,?)`,
		newID(), "", strings.ToLower(strings.TrimSpace(email)), tokenHash, time.Now().Add(ttl).UTC().Format(time.RFC3339), now)
	return err
}

func (s *Store) ConsumeMagicLink(ctx context.Context, tokenHash string) (string, error) {
	var id, email any
	err := s.DB.QueryRowContext(ctx, `SELECT id,email,expires_at FROM kp_magic_links WHERE token_hash=? AND used_at IS NULL`, tokenHash).Scan(&id, &email, new(any))
	if err != nil {
		return "", err
	}
	var exp any
	_ = s.DB.QueryRowContext(ctx, `SELECT expires_at FROM kp_magic_links WHERE token_hash=?`, tokenHash).Scan(&exp)
	if ParseTime(strAny(exp)).Before(time.Now()) {
		return "", ErrNotFound
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE kp_magic_links SET used_at=? WHERE id=?`, Now(), strAny(id))
	return strAny(email), nil
}

func (s *Store) CreateOAuthState(ctx context.Context, stateHash, provider, next string, ttl time.Duration) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_oauth_states(state,provider,bind_user_id,next,expires_at) VALUES(?,?,?,?,?)`,
		stateHash, provider, "", next, time.Now().Add(ttl).UTC().Format(time.RFC3339))
	return err
}

func (s *Store) ConsumeOAuthState(ctx context.Context, stateHash string) (provider, next string, err error) {
	var p, n string
	var exp any
	e := s.DB.QueryRowContext(ctx, `SELECT provider,next,expires_at FROM kp_oauth_states WHERE state=?`, stateHash).Scan(&p, &n, &exp)
	if e != nil {
		return "", "", e
	}
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_oauth_states WHERE state=?`, stateHash)
	if ParseTime(strAny(exp)).Before(time.Now()) {
		return "", "", ErrNotFound
	}
	return p, n, nil
}

// ---- newsletter ----

func (s *Store) SubscribeNewsletter(ctx context.Context, email, token string) (*model.NewsletterSub, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if existing, err := s.NewsletterByEmail(ctx, email); err == nil {
		if existing.Status == "active" {
			return existing, nil
		}
		_, _ = s.DB.ExecContext(ctx, `UPDATE kp_newsletter_subs SET status='pending', token=? WHERE id=?`, token, existing.ID)
		existing.Status = "pending"
		return existing, nil
	}
	id := newID()
	now := Now()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_newsletter_subs(id,email,status,token,created_at) VALUES(?,?,?,?,?)`, id, email, "pending", token, now)
	if err != nil {
		return nil, err
	}
	return &model.NewsletterSub{ID: id, Email: email, Status: "pending", CreatedAt: ParseTime(now)}, nil
}

func (s *Store) NewsletterByEmail(ctx context.Context, email string) (*model.NewsletterSub, error) {
	var sub model.NewsletterSub
	var created, confirmed, bounced any
	err := s.DB.QueryRowContext(ctx, `SELECT id,email,status,token,created_at,confirmed_at,bounced_at FROM kp_newsletter_subs WHERE email=?`, strings.ToLower(strings.TrimSpace(email))).
		Scan(&sub.ID, &sub.Email, &sub.Status, &sub.Token, &created, &confirmed, &bounced)
	if err != nil {
		return nil, err
	}
	sub.CreatedAt = ParseTime(strAny(created))
	sub.ConfirmedAt = timePtr(confirmed)
	sub.BouncedAt = timePtr(bounced)
	return &sub, nil
}

func (s *Store) ConfirmNewsletter(ctx context.Context, token string) (*model.NewsletterSub, error) {
	var id, email string
	err := s.DB.QueryRowContext(ctx, `SELECT id,email FROM kp_newsletter_subs WHERE token=?`, token).Scan(&id, &email)
	if err != nil {
		return nil, err
	}
	now := Now()
	if _, err := s.DB.ExecContext(ctx, `UPDATE kp_newsletter_subs SET status='active', confirmed_at=? WHERE id=?`, now, id); err != nil {
		return nil, err
	}
	return &model.NewsletterSub{ID: id, Email: email, Status: "active", ConfirmedAt: timePtr(now)}, nil
}

func (s *Store) UnsubscribeNewsletter(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_newsletter_subs SET status='unsubscribed' WHERE token=?`, token)
	return err
}

func (s *Store) ListNewsletter(ctx context.Context, status string) ([]*model.NewsletterSub, error) {
	q := `SELECT id,email,status,token,created_at,confirmed_at,bounced_at FROM kp_newsletter_subs`
	var args []any
	if status != "" {
		q += ` WHERE status=?`
		args = append(args, status)
	}
	q += ` ORDER BY created_at DESC`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.NewsletterSub
	for rows.Next() {
		var sub model.NewsletterSub
		var created, confirmed, bounced any
		if err := rows.Scan(&sub.ID, &sub.Email, &sub.Status, &sub.Token, &created, &confirmed, &bounced); err != nil {
			return nil, err
		}
		sub.CreatedAt = ParseTime(strAny(created))
		sub.ConfirmedAt = timePtr(confirmed)
		sub.BouncedAt = timePtr(bounced)
		out = append(out, &sub)
	}
	return out, rows.Err()
}

// ---- content types ----

func (s *Store) ListContentTypes(ctx context.Context) ([]*model.ContentType, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,slug,name,fields_json,created_at,updated_at FROM kp_content_types ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.ContentType
	for rows.Next() {
		var ct model.ContentType
		var created, updated any
		var rawF string
		if err := rows.Scan(&ct.ID, &ct.Slug, &ct.Name, &rawF, &created, &updated); err != nil {
			return nil, err
		}
		ct.Fields = []byte(rawF)
		if false {
			return nil, err
		}
		ct.CreatedAt = ParseTime(strAny(created))
		ct.UpdatedAt = ParseTime(strAny(updated))
		out = append(out, &ct)
	}
	return out, rows.Err()
}

func (s *Store) ContentTypeByID(ctx context.Context, id string) (*model.ContentType, error) {
	var ct model.ContentType
	var created, updated any
	var rawF string
	err := s.DB.QueryRowContext(ctx, `SELECT id,slug,name,fields_json,created_at,updated_at FROM kp_content_types WHERE id=?`, id).
		Scan(&ct.ID, &ct.Slug, &ct.Name, &rawF, &created, &updated)
	if err == nil {
		ct.Fields = []byte(rawF)
	}
	if err != nil {
		return nil, err
	}
	ct.CreatedAt = ParseTime(strAny(created))
	ct.UpdatedAt = ParseTime(strAny(updated))
	return &ct, nil
}

func (s *Store) SaveContentType(ctx context.Context, ct *model.ContentType) error {
	now := Now()
	if ct.ID == "" {
		ct.ID = newID()
		_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_content_types(id,slug,name,fields_json,created_at,updated_at) VALUES(?,?,?,?,?,?)`,
			ct.ID, ct.Slug, ct.Name, string(ct.Fields), now, now)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_content_types SET slug=?, name=?, fields_json=?, updated_at=? WHERE id=?`, ct.Slug, ct.Name, string(ct.Fields), now, ct.ID)
	return err
}

func (s *Store) DeleteContentType(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_content_types WHERE id=?`, id)
	return err
}

// ---- forms ----

func scanForm(row interface{ Scan(...any) error }) (*model.Form, error) {
	var f model.Form
	var enabled any
	var created, updated any
	var rawF string
	if err := row.Scan(&f.ID, &f.Slug, &f.Name, &rawF, &f.SuccessText, &f.NotifyEmail, &f.RedirectURL, &enabled, &created, &updated); err != nil {
		return nil, err
	}
	f.Fields = []byte(rawF)
	f.Enabled = strings.TrimSpace(strAny(enabled)) == "1" || strAny(enabled) == "true"
	f.CreatedAt = ParseTime(strAny(created))
	f.UpdatedAt = ParseTime(strAny(updated))
	return &f, nil
}

const formCols = `id,slug,name,fields_json,success_text,notify_email,redirect_url,enabled,created_at,updated_at`

func (s *Store) ListForms(ctx context.Context) ([]*model.Form, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+formCols+` FROM kp_forms ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Form
	for rows.Next() {
		f, err := scanForm(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) FormBySlug(ctx context.Context, slug string) (*model.Form, error) {
	return scanForm(s.DB.QueryRowContext(ctx, `SELECT `+formCols+` FROM kp_forms WHERE slug=?`, slug))
}

func (s *Store) SaveForm(ctx context.Context, f *model.Form) error {
	now := Now()
	en := 0
	if f.Enabled {
		en = 1
	}
	if f.ID == "" {
		f.ID = newID()
		_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_forms(id,slug,name,fields_json,success_text,notify_email,redirect_url,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			f.ID, f.Slug, f.Name, string(f.Fields), f.SuccessText, f.NotifyEmail, f.RedirectURL, en, now, now)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_forms SET slug=?, name=?, fields_json=?, success_text=?, notify_email=?, redirect_url=?, enabled=?, updated_at=? WHERE id=?`,
		f.Slug, f.Name, string(f.Fields), f.SuccessText, f.NotifyEmail, f.RedirectURL, en, now, f.ID)
	return err
}

func (s *Store) DeleteForm(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_forms WHERE id=?`, id)
	if err != nil {
		return err
	}
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_form_submissions WHERE form_id=?`, id)
	return nil
}

func (s *Store) SubmitForm(ctx context.Context, sub *model.FormSubmission) error {
	now := Now()
	sub.ID = newID()
	sub.CreatedAt = ParseTime(now)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_form_submissions(id,form_id,data_json,ip,user_agent,created_at) VALUES(?,?,?,?,?,?)`,
		sub.ID, sub.FormID, string(sub.Data), sub.IP, sub.UserAgent, now)
	return err
}

func (s *Store) ListFormSubmissions(ctx context.Context, formID string) ([]*model.FormSubmission, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,form_id,data_json,ip,user_agent,created_at,read_at FROM kp_form_submissions WHERE form_id=? ORDER BY created_at DESC`, formID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.FormSubmission
	for rows.Next() {
		var sub model.FormSubmission
		var created, read any
		var rawD string
		if err := rows.Scan(&sub.ID, &sub.FormID, &rawD, &sub.IP, &sub.UserAgent, &created, &read); err != nil {
			return nil, err
		}
		sub.Data = []byte(rawD)
		sub.CreatedAt = ParseTime(strAny(created))
		sub.ReadAt = timePtr(read)
		out = append(out, &sub)
	}
	return out, rows.Err()
}

// ---- content locks ----

func (s *Store) AcquireContentLock(ctx context.Context, contentID, userID, userName string, ttl time.Duration) (*model.ContentLock, bool, error) {
	now := time.Now().UTC()
	exp := now.Add(ttl)
	cur, err := s.ContentLock(ctx, contentID)
	if err == nil && cur != nil && cur.UserID != userID && cur.ExpiresAt.After(now) {
		return cur, false, nil
	}
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_content_locks WHERE content_id=? AND expires_at < ?`, contentID, now.Format(time.RFC3339))
	_, err = s.DB.ExecContext(ctx, `INSERT INTO kp_content_locks(content_id,user_id,user_name,expires_at) VALUES(?,?,?,?) ON CONFLICT(content_id) DO UPDATE SET user_id=excluded.user_id, user_name=excluded.user_name, expires_at=excluded.expires_at`,
		contentID, userID, userName, exp.Format(time.RFC3339))
	if err != nil {
		// fallback for dialects without ON CONFLICT syntax
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_content_locks WHERE content_id=?`, contentID)
		_, err = s.DB.ExecContext(ctx, `INSERT INTO kp_content_locks(content_id,user_id,user_name,expires_at) VALUES(?,?,?,?)`,
			contentID, userID, userName, exp.Format(time.RFC3339))
		if err != nil {
			return nil, false, err
		}
	}
	return &model.ContentLock{ContentID: contentID, UserID: userID, UserName: userName, ExpiresAt: exp}, true, nil
}

func (s *Store) ReleaseContentLock(ctx context.Context, contentID, userID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_content_locks WHERE content_id=? AND user_id=?`, contentID, userID)
	return err
}

func (s *Store) ContentLock(ctx context.Context, contentID string) (*model.ContentLock, error) {
	var l model.ContentLock
	var exp any
	err := s.DB.QueryRowContext(ctx, `SELECT content_id,user_id,user_name,expires_at FROM kp_content_locks WHERE content_id=?`, contentID).
		Scan(&l.ContentID, &l.UserID, &l.UserName, &exp)
	if err != nil {
		return nil, err
	}
	l.ExpiresAt = ParseTime(strAny(exp))
	if l.ExpiresAt.Before(time.Now().UTC()) {
		return nil, ErrNotFound
	}
	return &l, nil
}

// ---- webmentions ----

func (s *Store) CreateWebmention(ctx context.Context, w *model.Webmention) error {
	now := Now()
	w.ID = newID()
	w.CreatedAt = ParseTime(now)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_webmentions(id,source,target,content_id,author_name,excerpt,status,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		w.ID, w.Source, w.Target, w.ContentID, w.AuthorName, w.Excerpt, w.Status, now)
	return err
}

func (s *Store) ListWebmentions(ctx context.Context, status string) ([]*model.Webmention, error) {
	q := `SELECT id,source,target,content_id,author_name,excerpt,status,created_at FROM kp_webmentions`
	var args []any
	if status != "" {
		q += ` WHERE status=?`
		args = append(args, status)
	}
	q += ` ORDER BY created_at DESC`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Webmention
	for rows.Next() {
		var w model.Webmention
		var created any
		if err := rows.Scan(&w.ID, &w.Source, &w.Target, &w.ContentID, &w.AuthorName, &w.Excerpt, &w.Status, &created); err != nil {
			return nil, err
		}
		w.CreatedAt = ParseTime(strAny(created))
		out = append(out, &w)
	}
	return out, rows.Err()
}

func (s *Store) SetWebmentionStatus(ctx context.Context, id, status string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_webmentions SET status=? WHERE id=?`, status, id)
	return err
}

var _ = sql.ErrNoRows
