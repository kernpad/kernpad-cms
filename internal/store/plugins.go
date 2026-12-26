package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"kernpad/internal/model"
)

const pluginCols = `id,name,version,manifest,dir,enabled,status,signature,checksum,last_error,installed_at,updated_at`

func scanPlugin(row interface{ Scan(...any) error }) (*model.Plugin, error) {
	var p model.Plugin
	var enabled int
	var installed, updated string
	if err := row.Scan(&p.ID, &p.Name, &p.Version, &p.Manifest, &p.Dir, &enabled, &p.Status, &p.Signature, &p.Checksum, &p.LastError, &installed, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	p.Enabled = enabled == 1
	p.InstalledAt = ParseTime(installed)
	p.UpdatedAt = ParseTime(updated)
	return &p, nil
}

func (s *Store) UpsertPlugin(ctx context.Context, p *model.Plugin) error {
	now := time.Now().UTC()
	if p.InstalledAt.IsZero() {
		p.InstalledAt = now
	}
	p.UpdatedAt = now
	enabled := 0
	if p.Enabled {
		enabled = 1
	}
	upsert := s.DB.D.Upsert("kp_plugins",
		[]string{"id", "name", "version", "manifest", "dir", "enabled", "status", "signature", "checksum", "last_error", "installed_at", "updated_at"},
		[]string{"id"},
		[]string{"version", "manifest", "dir", "enabled", "status", "signature", "checksum", "last_error", "updated_at"})
	_, err := s.DB.ExecContext(ctx, upsert,
		p.ID, p.Name, p.Version, p.Manifest, p.Dir, enabled, p.Status, p.Signature, p.Checksum, p.LastError,
		FormatTime(p.InstalledAt), FormatTime(p.UpdatedAt))
	return err
}

func (s *Store) ListPlugins(ctx context.Context) ([]model.Plugin, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+pluginCols+` FROM kp_plugins ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Plugin
	for rows.Next() {
		p, err := scanPlugin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) PluginByID(ctx context.Context, id string) (*model.Plugin, error) {
	return scanPlugin(s.DB.QueryRowContext(ctx, `SELECT `+pluginCols+` FROM kp_plugins WHERE id=?`, id))
}

func (s *Store) SetPluginEnabled(ctx context.Context, id string, enabled bool) error {
	v := 0
	if enabled {
		v = 1
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_plugins SET enabled=?, status=?, updated_at=? WHERE id=?`,
		v, map[bool]string{true: "active", false: "disabled"}[enabled], Now(), id)
	return err
}

func (s *Store) SetPluginError(ctx context.Context, id, msg string) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE kp_plugins SET last_error=?, status='error', updated_at=? WHERE id=?`, msg, Now(), id)
}

// MarkPluginReady records a successful load: status active and no error.
func (s *Store) MarkPluginReady(ctx context.Context, id string) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE kp_plugins SET status='active', last_error='', updated_at=? WHERE id=?`, Now(), id)
}
func (s *Store) DeletePlugin(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_plugins WHERE id=?`, id)
	return err
}

func (s *Store) CountPlugins(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_plugins`).Scan(&n)
	return n, err
}

func (s *Store) EnabledPlugins(ctx context.Context) ([]model.Plugin, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+pluginCols+` FROM kp_plugins WHERE enabled=1 AND status IN ('active','installed')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Plugin
	for rows.Next() {
		p, err := scanPlugin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}
