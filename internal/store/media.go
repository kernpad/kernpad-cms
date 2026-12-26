package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"kernpad/internal/model"
)

const mediaCols = `id,name,path,mime,size,width,height,sha256,alt,folder,COALESCE(created_by,''),created_at`

func scanMedia(row interface{ Scan(...any) error }) (*model.Media, error) {
	var m model.Media
	var created string
	if err := row.Scan(&m.ID, &m.Name, &m.Path, &m.Mime, &m.Size, &m.Width, &m.Height, &m.SHA256, &m.Alt, &m.Folder, &m.CreatedBy, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	m.CreatedAt = ParseTime(created)
	m.URL = localMediaURL(m.Path)
	return &m, nil
}

func (s *Store) CreateMedia(ctx context.Context, m *model.Media) error {
	if m.ID == "" {
		m.ID = newID()
	}
	m.CreatedAt = time.Now().UTC()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_media(id,name,path,mime,size,width,height,sha256,alt,created_by,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`, m.ID, m.Name, m.Path, m.Mime, m.Size, m.Width, m.Height, m.SHA256, m.Alt, nullStr(m.CreatedBy), FormatTime(m.CreatedAt))
	return err
}

func (s *Store) MediaByID(ctx context.Context, id string) (*model.Media, error) {
	m, err := scanMedia(s.DB.QueryRowContext(ctx, `SELECT `+mediaCols+` FROM kp_media WHERE id=?`, id))
	if err != nil {
		return nil, err
	}
	m.URL = localMediaURL(m.Path)
	return m, nil
}

func (s *Store) ListMedia(ctx context.Context, q, kind string, unused bool, page, size int) ([]model.Media, int, error) {
	return s.ListMediaIn(ctx, q, kind, "", unused, page, size)
}

// ListMediaIn filters by folder as well.
func (s *Store) ListMediaIn(ctx context.Context, q, kind, folder string, unused bool, page, size int) ([]model.Media, int, error) {
	where := []string{"1=1"}
	args := []any{}
	if q != "" {
		where = append(where, "(name LIKE ? OR alt LIKE ?)")
		v := "%" + q + "%"
		args = append(args, v, v)
	}
	if kind == "image" {
		where = append(where, "mime LIKE 'image/%'")
	}
	if folder != "" {
		where = append(where, "folder=?")
		args = append(args, folder)
	}
	if unused {
		where = append(where, "NOT EXISTS (SELECT 1 FROM kp_media_refs r WHERE r.media_id=kp_media.id)")
	}
	clause := " WHERE " + strings.Join(where, " AND ")
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_media`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	page, size = normalizePage(page, size, 40)
	rows, err := s.DB.QueryContext(ctx, `SELECT `+mediaCols+` FROM kp_media`+clause+` ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []model.Media
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *m)
	}
	return out, total, rows.Err()
}

func (s *Store) DeleteMedia(ctx context.Context, id string) (*model.Media, error) {
	m, err := s.MediaByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if n, err := s.MediaUsage(ctx, id); err != nil {
		return nil, err
	} else if n > 0 {
		return nil, ErrMediaInUse
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM kp_media WHERE id=?`, id); err != nil {
		return nil, err
	}
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_media_refs WHERE media_id=?`, id)
	return m, nil
}

func (s *Store) UpdateMediaAlt(ctx context.Context, id, alt string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_media SET alt=? WHERE id=?`, alt, id)
	return err
}

// UpdateMediaFile refreshes the stored metadata after an in-place replace.
func (s *Store) UpdateMediaFile(ctx context.Context, id string, size int64, width, height int, mimeType string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_media SET size=?, width=?, height=?, mime=? WHERE id=?`, size, width, height, mimeType, id)
	return err
}

func (s *Store) CountMedia(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_media`).Scan(&n)
	return n, err
}

func (s *Store) MediaSize(ctx context.Context) (int64, error) {
	var n sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT SUM(size) FROM kp_media`).Scan(&n)
	return n.Int64, err
}

// MediaURL resolves a media id to its public URL ("" when missing).
func (s *Store) MediaURL(ctx context.Context, id string) string {
	if id == "" {
		return ""
	}
	var p string
	if err := s.DB.QueryRowContext(ctx, `SELECT path FROM kp_media WHERE id=?`, id).Scan(&p); err != nil {
		return ""
	}
	if s.MediaBaseURL != "" {
		return strings.TrimRight(s.MediaBaseURL, "/") + "/" + strings.TrimLeft(p, "/")
	}
	return localMediaURL(p)
}

// MediaURLFor resolves a media id to a derived URL.
// suffix is "", ".webp" or ".thumb.jpg"; local files use ?f=webp / ?f=thumb.
func (s *Store) MediaURLFor(ctx context.Context, id, suffix string) string {
	base := s.MediaURL(ctx, id)
	if base == "" {
		return ""
	}
	if s.MediaBaseURL != "" {
		return base + suffix
	}
	switch suffix {
	case ".webp":
		return base + "?f=webp"
	case ".thumb.jpg":
		return base + "?f=thumb"
	}
	return base
}

// MediaPath resolves a media id to its file path relative to the media dir.
func (s *Store) MediaPath(ctx context.Context, id string) (string, error) {
	var p string
	if err := s.DB.QueryRowContext(ctx, `SELECT path FROM kp_media WHERE id=?`, id).Scan(&p); err != nil {
		return "", ErrNotFound
	}
	return p, nil
}

// localMediaURL keeps object-storage keys (prefixed with media/) from being
// double-prefixed when the site falls back to local storage.
func localMediaURL(p string) string {
	if strings.HasPrefix(p, "media/") {
		return "/" + p
	}
	return "/media/" + p
}

// UpdateMediaPath swaps the stored file path (used by the transcode job).
func (s *Store) UpdateMediaPath(ctx context.Context, id, path string, size int64, mimeType string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_media SET path=?, size=?, mime=? WHERE id=?`, path, size, mimeType, id)
	return err
}
