package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"kernpad/internal/model"
)

const contentCols = `c.id,c.type,c.slug,c.title,c.excerpt,c.content_raw,c.content_html,c.status,c.version,c.author_id,
	COALESCE(NULLIF(u.display_name,''),u.username),COALESCE(u.avatar_media_id,''),COALESCE(c.parent_id,''),c.sort_order,
	c.template,c.pinned,c.featured,COALESCE(c.cover_media_id,''),c.seo_title,c.seo_description,c.canonical_url,
	COALESCE(c.lang,''),COALESCE(c.group_id,''),COALESCE(c.access,'public'),COALESCE(c.custom_type,''),COALESCE(c.custom_fields,'{}'),
	COALESCE(c.scheduled_at,''),COALESCE(c.published_at,''),c.created_at,c.updated_at,COALESCE(c.deleted_at,'')`

func scanContent(row interface{ Scan(...any) error }) (*model.Content, error) {
	var c model.Content
	var sched, pub, created, updated, deleted string
	var customFields string
	var pinned, featured int
	err := row.Scan(&c.ID, &c.Type, &c.Slug, &c.Title, &c.Excerpt, &c.ContentRaw, &c.ContentHTML, &c.Status,
		&c.Version, &c.AuthorID, &c.AuthorName, &c.AuthorAvatarID, &c.ParentID, &c.SortOrder, &c.Template,
		&pinned, &featured, &c.CoverMediaID, &c.SEOTitle, &c.SEODescription, &c.CanonicalURL, &c.Lang, &c.GroupID,
		&c.Access, &c.CustomType, &customFields, &sched, &pub, &created, &updated, &deleted)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	c.Pinned = pinned != 0
	c.Featured = featured != 0
	if c.Access == "" {
		c.Access = "public"
	}
	if customFields == "" {
		customFields = "{}"
	}
	c.CustomFields = json.RawMessage(customFields)
	if sched != "" {
		t := ParseTime(sched)
		c.ScheduledAt = &t
	}
	if pub != "" {
		t := ParseTime(pub)
		c.PublishedAt = &t
	}
	c.CreatedAt = ParseTime(created)
	c.UpdatedAt = ParseTime(updated)
	if deleted != "" {
		t := ParseTime(deleted)
		c.DeletedAt = &t
	}
	return &c, nil
}

// CreateContent inserts a content row and its search index entry.
func (s *Store) CreateContent(ctx context.Context, c *model.Content) error {
	if c.ID == "" {
		c.ID = newID()
		if c.Lang == "" {
			c.Lang = "zh-CN"
		}
		if c.GroupID == "" {
			c.GroupID = c.ID
		}
	}
	now := time.Now().UTC()
	c.CreatedAt, c.UpdatedAt = now, now
	c.Version = 1
	slug, err := s.uniqueSlug(ctx, c.Type, c.Slug, c.ID)
	if err != nil {
		return err
	}
	c.Slug = slug
	_, err = s.DB.ExecContext(ctx, `INSERT INTO kp_content(id,type,slug,title,excerpt,content_raw,content_html,status,version,author_id,
		parent_id,sort_order,template,pinned,featured,cover_media_id,seo_title,seo_description,canonical_url,lang,group_id,
		access,custom_type,custom_fields,scheduled_at,published_at,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.Type, c.Slug, c.Title, c.Excerpt, c.ContentRaw, c.ContentHTML, c.Status, c.Version, c.AuthorID,
		nullStr(c.ParentID), c.SortOrder, c.Template, b2i(c.Pinned), b2i(c.Featured), nullStr(c.CoverMediaID), c.SEOTitle, c.SEODescription, c.CanonicalURL, c.Lang, c.GroupID,
		accessOf(c), c.CustomType, rawOrObj(c.CustomFields),
		nullTime(c.ScheduledAt), nullTime(c.PublishedAt), FormatTime(c.CreatedAt), FormatTime(c.UpdatedAt))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ErrConflict
		}
		return err
	}
	s.setContentTaxonomies(ctx, c.ID, c.Categories, "category")
	s.setContentTaxonomies(ctx, c.ID, c.Tags, "tag")
	if err := s.RebuildMediaRefs(ctx, c.ID, c.ContentHTML, c.CoverMediaID); err != nil {
		return err
	}
	return s.Reindex(ctx, c)
}

// UpdateContent saves an edit, enforcing optimistic locking on version. The
// previous revision is archived first.
func (s *Store) UpdateContent(ctx context.Context, c *model.Content, expected int, changeSummary string) error {
	old, err := s.ContentByID(ctx, c.ID)
	if err != nil {
		return err
	}
	if expected > 0 && old.Version != expected {
		return ErrConflict
	}
	if old.Slug != c.Slug {
		if _, err := s.uniqueSlug(ctx, c.Type, c.Slug, c.ID); err != nil {
			return err
		}
		_, _ = s.DB.ExecContext(ctx, `INSERT INTO kp_slug_history(content_id,type,old_slug,new_slug,created_at) VALUES(?,?,?,?,?)`,
			c.ID, c.Type, old.Slug, c.Slug, Now())
	} else {
		c.Slug = old.Slug
	}
	c.Version = old.Version + 1
	c.UpdatedAt = time.Now().UTC()

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `UPDATE kp_content SET slug=?,title=?,excerpt=?,content_raw=?,content_html=?,status=?,
		version=?,parent_id=?,sort_order=?,template=?,pinned=?,featured=?,cover_media_id=?,seo_title=?,seo_description=?,canonical_url=?,lang=?,group_id=?,
		access=?,custom_type=?,custom_fields=?,scheduled_at=?,published_at=?,updated_at=? WHERE id=? AND version=?`,
		c.Slug, c.Title, c.Excerpt, c.ContentRaw, c.ContentHTML, c.Status, c.Version, nullStr(c.ParentID), c.SortOrder,
		c.Template, b2i(c.Pinned), b2i(c.Featured), nullStr(c.CoverMediaID), c.SEOTitle, c.SEODescription, c.CanonicalURL, c.Lang, c.GroupID,
		accessOf(c), c.CustomType, rawOrObj(c.CustomFields), nullTime(c.ScheduledAt), nullTime(c.PublishedAt), FormatTime(c.UpdatedAt), c.ID, old.Version)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO kp_revisions(id,content_id,version,title,content_raw,content_html,author_id,change_summary,created_at)
		VALUES(?,?,?,?,?,?,?,?,?)`, newID(), old.ID, old.Version, old.Title, old.ContentRaw, old.ContentHTML, old.AuthorID, changeSummary, Now()); err != nil {
		return err
	}
	if err := s.pruneRevisionsTx(ctx, tx, c.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.setContentTaxonomies(ctx, c.ID, c.Categories, "category")
	s.setContentTaxonomies(ctx, c.ID, c.Tags, "tag")
	if err := s.RebuildMediaRefs(ctx, c.ID, c.ContentHTML, c.CoverMediaID); err != nil {
		return err
	}
	return s.Reindex(ctx, c)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func accessOf(c *model.Content) string {
	if c == nil || c.Access == "" {
		return "public"
	}
	return c.Access
}

func rawOrObj(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	return string(raw)
}

func nullTime(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return FormatTime(*t)
}

func (s *Store) uniqueSlug(ctx context.Context, typ, slug, excludeID string) (string, error) {
	base := slug
	for i := 2; i < 1000; i++ {
		var n int
		err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_content WHERE type=? AND slug=? AND deleted_at IS NULL AND id<>?`,
			typ, slug, excludeID).Scan(&n)
		if err != nil {
			return "", err
		}
		if n == 0 {
			return slug, nil
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return "", ErrConflict
}

func (s *Store) ContentByID(ctx context.Context, id string) (*model.Content, error) {
	c, err := scanContent(s.DB.QueryRowContext(ctx, `SELECT `+contentCols+` FROM kp_content c JOIN kp_users u ON u.id=c.author_id WHERE c.id=?`, id))
	if err != nil {
		return nil, err
	}
	s.loadTaxonomies(ctx, c)
	return c, nil
}

// ContentBySlug finds a live (non-trashed) content by type and slug.
func (s *Store) ContentBySlug(ctx context.Context, typ, slug string) (*model.Content, error) {
	c, err := scanContent(s.DB.QueryRowContext(ctx, `SELECT `+contentCols+` FROM kp_content c JOIN kp_users u ON u.id=c.author_id
		WHERE c.type=? AND c.slug=? AND c.deleted_at IS NULL`, typ, slug))
	if err != nil {
		return nil, err
	}
	s.loadTaxonomies(ctx, c)
	return c, nil
}

func (s *Store) RedirectForSlug(ctx context.Context, typ, oldSlug string) (string, bool) {
	var newSlug string
	err := s.DB.QueryRowContext(ctx, `SELECT new_slug FROM kp_slug_history WHERE type=? AND old_slug=? ORDER BY id DESC LIMIT 1`, typ, oldSlug).Scan(&newSlug)
	if err != nil {
		return "", false
	}
	return newSlug, true
}

func (s *Store) loadTaxonomies(ctx context.Context, c *model.Content) {
	rows, err := s.DB.QueryContext(ctx, `SELECT t.id,t.kind,t.name,t.slug,t.description,t.sort_order,t.created_at
		FROM kp_taxonomy t JOIN kp_content_taxonomy ct ON ct.taxonomy_id=t.id WHERE ct.content_id=? ORDER BY t.sort_order,t.name`, c.ID)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var t model.Taxonomy
		var created string
		if err := rows.Scan(&t.ID, &t.Kind, &t.Name, &t.Slug, &t.Description, &t.SortOrder, &created); err != nil {
			return
		}
		t.CreatedAt = ParseTime(created)
		if t.Kind == "category" {
			c.Categories = append(c.Categories, t)
		} else {
			c.Tags = append(c.Tags, t)
		}
	}
}

func (s *Store) setContentTaxonomies(ctx context.Context, contentID string, items []model.Taxonomy, kind string) {
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_content_taxonomy WHERE content_id=? AND taxonomy_id IN (SELECT id FROM kp_taxonomy WHERE kind=?)`, contentID, kind)
	for _, t := range items {
		id := t.ID
		if id == "" {
			_ = s.DB.QueryRowContext(ctx, `SELECT id FROM kp_taxonomy WHERE kind=? AND slug=?`, kind, t.Slug).Scan(&id)
		}
		if id == "" {
			continue
		}
		_, _ = s.DB.ExecContext(ctx, s.DB.D.InsertIgnore("kp_content_taxonomy", "content_id", "taxonomy_id"), contentID, id)
	}
}

// Reindex refreshes the search token row for one content item.
func (s *Store) Reindex(ctx context.Context, c *model.Content) error {
	tags := make([]string, 0, len(c.Tags))
	for _, t := range c.Tags {
		tags = append(tags, t.Name)
	}
	cats := make([]string, 0, len(c.Categories))
	for _, t := range c.Categories {
		cats = append(cats, t.Name)
	}
	blob := c.Title + " " + c.Title + " " + c.Excerpt + " " + c.ContentRaw + " " + strings.Join(tags, " ") + " " + strings.Join(cats, " ")
	tokens := s.searchTokens(ctx, blob)
	upsert := s.DB.D.Upsert("kp_search_index", []string{"content_id", "type", "tokens"}, []string{"content_id"}, []string{"tokens", "type"})
	_, err := s.DB.ExecContext(ctx, upsert, c.ID, c.Type, " "+strings.Join(tokens, " ")+" ")
	if err != nil {
		return err
	}
	return s.replaceSearchTokens(ctx, c.ID, tokens)
}

func (s *Store) RemoveFromIndex(ctx context.Context, id string) {
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_search_index WHERE content_id=?`, id)
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_search_tokens WHERE content_id=?`, id)
}

type ContentFilter struct {
	Type         string
	Status       string
	AuthorID     string
	Query        string
	TaxonomyID   string
	Page         int
	Size         int
	Sort         string
	IncludeTrash bool
}

// ListContent returns a page of content plus the total count.
func (s *Store) ListContent(ctx context.Context, f ContentFilter) ([]*model.Content, int, error) {
	var where []string
	var args []any
	if f.Type != "" {
		where = append(where, "c.type = ?")
		args = append(args, f.Type)
	}
	if f.Status != "" {
		where = append(where, "c.status = ?")
		args = append(args, f.Status)
	} else if !f.IncludeTrash {
		where = append(where, "c.status <> 'trash'")
	}
	if f.AuthorID != "" {
		where = append(where, "c.author_id = ?")
		args = append(args, f.AuthorID)
	}
	if f.Query != "" {
		where = append(where, "(c.title LIKE ? OR c.content_raw LIKE ? OR c.slug LIKE ?)")
		v := "%" + f.Query + "%"
		args = append(args, v, v, v)
	}
	if f.TaxonomyID != "" {
		where = append(where, "c.id IN (SELECT content_id FROM kp_content_taxonomy WHERE taxonomy_id = ?)")
		args = append(args, f.TaxonomyID)
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM kp_content c"+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "c.updated_at DESC"
	switch f.Sort {
	case "created":
		order = "c.created_at DESC"
	case "published":
		order = "COALESCE(c.published_at, c.created_at) DESC"
	case "pinned":
		order = "c.pinned DESC, COALESCE(c.published_at, c.updated_at) DESC"
	case "title":
		order = "c.title ASC"
	case "oldest":
		order = "c.created_at ASC"
	}
	page, size := normalizePage(f.Page, f.Size, 20)
	rows, err := s.DB.QueryContext(ctx, `SELECT `+contentCols+` FROM kp_content c JOIN kp_users u ON u.id=c.author_id`+clause+
		` ORDER BY `+order+` LIMIT ? OFFSET ?`, append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*model.Content
	for rows.Next() {
		c, err := scanContent(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

func (s *Store) PublishedPosts(ctx context.Context, page, size int, taxonomyID string) ([]*model.Content, int, error) {
	f := ContentFilter{Type: "post", Status: model.ContentPublished, TaxonomyID: taxonomyID, Page: page, Size: size, Sort: "published"}
	return s.ListContent(ctx, f)
}

func (s *Store) Pages(ctx context.Context) ([]*model.Content, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+contentCols+` FROM kp_content c JOIN kp_users u ON u.id=c.author_id
		WHERE c.type='page' AND c.status='published' AND c.deleted_at IS NULL ORDER BY c.sort_order, c.title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Content
	for rows.Next() {
		c, err := scanContent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) AllPagesAdmin(ctx context.Context) ([]*model.Content, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+contentCols+` FROM kp_content c JOIN kp_users u ON u.id=c.author_id
		WHERE c.type='page' AND c.deleted_at IS NULL ORDER BY c.sort_order, c.title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Content
	for rows.Next() {
		c, err := scanContent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SetContentStatus(ctx context.Context, id, status string) error {
	now := Now()
	switch status {
	case model.ContentPublished:
		_, err := s.DB.ExecContext(ctx, `UPDATE kp_content SET status=?, published_at=COALESCE(published_at,?), scheduled_at=NULL, updated_at=?, version=version+1 WHERE id=?`, status, now, now, id)
		return err
	case model.ContentScheduled:
		_, err := s.DB.ExecContext(ctx, `UPDATE kp_content SET status=?, updated_at=?, version=version+1 WHERE id=?`, status, now, id)
		return err
	case model.ContentTrash:
		_, err := s.DB.ExecContext(ctx, `UPDATE kp_content SET status=?, deleted_at=?, updated_at=?, version=version+1 WHERE id=?`, status, now, now, id)
		return err
	case model.ContentDraft:
		_, err := s.DB.ExecContext(ctx, `UPDATE kp_content SET status=?, deleted_at=NULL, published_at=NULL, scheduled_at=NULL, updated_at=?, version=version+1 WHERE id=?`, status, now, id)
		return err
	default:
		_, err := s.DB.ExecContext(ctx, `UPDATE kp_content SET status=?, updated_at=?, version=version+1 WHERE id=?`, status, now, id)
		return err
	}
}

func (s *Store) PublishDue(ctx context.Context) (int, error) {
	now := Now()
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_content SET status='published', published_at=COALESCE(published_at,?), updated_at=?, version=version+1
		WHERE status='scheduled' AND scheduled_at IS NOT NULL AND scheduled_at <= ?`, now, now, now)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (s *Store) PurgeContent(ctx context.Context, id string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{`DELETE FROM kp_revisions WHERE content_id=?`, `DELETE FROM kp_content_taxonomy WHERE content_id=?`,
		`DELETE FROM kp_search_index WHERE content_id=?`, `DELETE FROM kp_search_tokens WHERE content_id=?`, `DELETE FROM kp_comments WHERE content_id=?`,
		`DELETE FROM kp_media_refs WHERE content_id=?`, `DELETE FROM kp_reviews WHERE content_id=?`, `DELETE FROM kp_content_locks WHERE content_id=?`,
		`DELETE FROM kp_content WHERE id=?`} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ListRevisions(ctx context.Context, contentID string) ([]model.Revision, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT r.id,r.content_id,r.version,r.title,r.content_raw,r.content_html,r.author_id,
		COALESCE(NULLIF(u.display_name,''),u.username),r.change_summary,r.created_at
		FROM kp_revisions r LEFT JOIN kp_users u ON u.id=r.author_id WHERE r.content_id=? ORDER BY r.version DESC LIMIT 100`, contentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Revision
	for rows.Next() {
		var r model.Revision
		var created string
		if err := rows.Scan(&r.ID, &r.ContentID, &r.Version, &r.Title, &r.ContentRaw, &r.ContentHTML, &r.AuthorID, &r.AuthorName, &r.ChangeSummary, &created); err != nil {
			return nil, err
		}
		r.CreatedAt = ParseTime(created)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) Revision(ctx context.Context, id string) (*model.Revision, error) {
	var r model.Revision
	var created string
	err := s.DB.QueryRowContext(ctx, `SELECT r.id,r.content_id,r.version,r.title,r.content_raw,r.content_html,r.author_id,
		COALESCE(NULLIF(u.display_name,''),u.username),r.change_summary,r.created_at
		FROM kp_revisions r LEFT JOIN kp_users u ON u.id=r.author_id WHERE r.id=?`, id).
		Scan(&r.ID, &r.ContentID, &r.Version, &r.Title, &r.ContentRaw, &r.ContentHTML, &r.AuthorID, &r.AuthorName, &r.ChangeSummary, &created)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	r.CreatedAt = ParseTime(created)
	return &r, nil
}

type StatusCount struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

func (s *Store) ContentCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM kp_content GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

func (s *Store) CountContent(ctx context.Context, typ, status string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_content WHERE type=? AND status=?`, typ, status).Scan(&n)
	return n, err
}

func (s *Store) TrashOlderThan(ctx context.Context, d time.Duration) (int, error) {
	before := time.Now().UTC().Add(-d)
	ids, err := s.PurgeTrash(ctx, &before)
	if err != nil {
		return 0, err
	}
	return len(ids), nil
}

// TypeStatusCounts groups content by "type:status" for the dashboard.
func (s *Store) TypeStatusCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT type, status, COUNT(*) FROM kp_content GROUP BY type, status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var typ, status string
		var n int
		if err := rows.Scan(&typ, &status, &n); err != nil {
			return nil, err
		}
		out[typ+":"+status] = n
	}
	return out, rows.Err()
}
