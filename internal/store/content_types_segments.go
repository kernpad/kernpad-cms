package store

import (
	"context"
	"encoding/json"
	"time"

	"kernpad/internal/model"
)

// ContentTypeBySlug returns a content type definition by its slug.
func (s *Store) ContentTypeBySlug(ctx context.Context, slug string) (*model.ContentType, error) {
	var ct model.ContentType
	var created, updated any
	var fields string
	err := s.DB.QueryRowContext(ctx, `SELECT id,slug,name,fields_json,created_at,updated_at FROM kp_content_types WHERE slug=?`, slug).
		Scan(&ct.ID, &ct.Slug, &ct.Name, &fields, &created, &updated)
	if err != nil {
		return nil, err
	}
	ct.Fields = json.RawMessage(fields)
	ct.CreatedAt = ParseTime(strAny(created))
	ct.UpdatedAt = ParseTime(strAny(updated))
	return &ct, nil
}

// NewsletterRecipients returns active newsletter subscribers filtered by reader
// segment: "all" (everyone), "member" (active readers with a member plan, or
// free readers when the plan is explicitly marked), "free" (everyone else).
func (s *Store) NewsletterRecipients(ctx context.Context, segment string) ([]*model.NewsletterSub, error) {
	segment = normalizeSegment(segment)
	if segment == "all" {
		return s.ListNewsletter(ctx, "active")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT n.id,n.email,n.status,n.token,n.created_at,n.confirmed_at,n.bounced_at,
		r.id,r.email,r.name,r.password_hash,r.plan,r.plan_expires_at,r.status,r.created_at,r.updated_at
		FROM kp_newsletter_subs n LEFT JOIN kp_readers r ON r.email=n.email
		WHERE n.status='active' ORDER BY n.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.NewsletterSub
	for rows.Next() {
		var sub model.NewsletterSub
		var created, confirmed, bounced any
		var rid, remail, rname, rhash, rplan, rstatus, rcreated, rupdated any
		var rexpires any
		if err := rows.Scan(&sub.ID, &sub.Email, &sub.Status, &sub.Token, &created, &confirmed, &bounced,
			&rid, &remail, &rname, &rhash, &rplan, &rexpires, &rstatus, &rcreated, &rupdated); err != nil {
			return nil, err
		}
		sub.CreatedAt = ParseTime(strAny(created))
		sub.ConfirmedAt = timePtr(confirmed)
		sub.BouncedAt = timePtr(bounced)
		reader := &model.Reader{
			ID: strAny(rid), Email: strAny(remail), Name: strAny(rname), PasswordHash: strAny(rhash),
			Plan: strAny(rplan), PlanExpires: timePtr(rexpires), Status: strAny(rstatus),
		}
		if reader.Plan == "" {
			reader.Plan = "free"
		}
		isMember := reader.IsMember()
		if (segment == "member" && isMember) || (segment == "free" && !isMember) {
			out = append(out, &sub)
		}
	}
	return out, rows.Err()
}

func normalizeSegment(seg string) string {
	switch seg {
	case "member", "free":
		return seg
	default:
		return "all"
	}
}

// ExpireReaders downgrades member readers whose plan has expired back to free.
func (s *Store) ExpireReaders(ctx context.Context) (int, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_readers SET plan='free', plan_expires_at=NULL, updated_at=?
		WHERE plan='member' AND plan_expires_at IS NOT NULL AND plan_expires_at < ?`, Now(), now)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ApprovedWebmentionsByContent lists approved webmentions pointing at content.
func (s *Store) ApprovedWebmentionsByContent(ctx context.Context, contentID string) ([]*model.Webmention, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,source,target,content_id,author_name,excerpt,status,created_at
		FROM kp_webmentions WHERE content_id=? AND status='approved' ORDER BY created_at DESC`, contentID)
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
