package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"kernpad/internal/model"
)

func (s *Store) ListTaxonomy(ctx context.Context, kind string, withCounts bool) ([]model.Taxonomy, error) {
	q := `SELECT t.id,t.kind,t.name,t.slug,COALESCE(t.parent_id,''),t.description,t.sort_order,t.created_at`
	if withCounts {
		q += `, (SELECT COUNT(*) FROM kp_content_taxonomy ct JOIN kp_content c ON c.id=ct.content_id
			WHERE ct.taxonomy_id=t.id AND c.status='published' AND c.deleted_at IS NULL)`
	}
	q += ` FROM kp_taxonomy t`
	args := []any{}
	if kind != "" {
		q += ` WHERE t.kind=?`
		args = append(args, kind)
	}
	q += ` ORDER BY t.sort_order, t.name`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Taxonomy{}
	for rows.Next() {
		var t model.Taxonomy
		var created string
		if withCounts {
			if err := rows.Scan(&t.ID, &t.Kind, &t.Name, &t.Slug, &t.ParentID, &t.Description, &t.SortOrder, &created, &t.Count); err != nil {
				return nil, err
			}
		} else {
			if err := rows.Scan(&t.ID, &t.Kind, &t.Name, &t.Slug, &t.ParentID, &t.Description, &t.SortOrder, &created); err != nil {
				return nil, err
			}
		}
		t.CreatedAt = ParseTime(created)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) TaxonomyBySlug(ctx context.Context, kind, slug string) (*model.Taxonomy, error) {
	return s.scanTaxonomy(s.DB.QueryRowContext(ctx, `SELECT id,kind,name,slug,COALESCE(parent_id,''),description,sort_order,created_at
		FROM kp_taxonomy WHERE kind=? AND slug=?`, kind, slug))
}

func (s *Store) TaxonomyByID(ctx context.Context, id string) (*model.Taxonomy, error) {
	return s.scanTaxonomy(s.DB.QueryRowContext(ctx, `SELECT id,kind,name,slug,COALESCE(parent_id,''),description,sort_order,created_at
		FROM kp_taxonomy WHERE id=?`, id))
}

func (s *Store) scanTaxonomy(row interface{ Scan(...any) error }) (*model.Taxonomy, error) {
	var t model.Taxonomy
	var created string
	if err := row.Scan(&t.ID, &t.Kind, &t.Name, &t.Slug, &t.ParentID, &t.Description, &t.SortOrder, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	t.CreatedAt = ParseTime(created)
	return &t, nil
}

func (s *Store) CreateTaxonomy(ctx context.Context, t *model.Taxonomy) error {
	if t.ID == "" {
		t.ID = newID()
	}
	t.CreatedAt = time.Now().UTC()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_taxonomy(id,kind,name,slug,parent_id,description,sort_order,created_at)
		VALUES(?,?,?,?,?,?,?,?)`, t.ID, t.Kind, t.Name, t.Slug, nullStr(t.ParentID), t.Description, t.SortOrder, FormatTime(t.CreatedAt))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrConflict
	}
	return err
}

func (s *Store) UpdateTaxonomy(ctx context.Context, t *model.Taxonomy) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_taxonomy SET name=?,slug=?,parent_id=?,description=?,sort_order=? WHERE id=?`,
		t.Name, t.Slug, nullStr(t.ParentID), t.Description, t.SortOrder, t.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteTaxonomy(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_taxonomy WHERE id=?`, id)
	return err
}

// TaxonomyIDsForContent is used by the editor to preselect terms.
func (s *Store) TaxonomyIDsForContent(ctx context.Context, contentID string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT taxonomy_id FROM kp_content_taxonomy WHERE content_id=?`, contentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Store) CountTaxonomy(ctx context.Context, kind string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_taxonomy WHERE kind=?`, kind).Scan(&n)
	return n, err
}
