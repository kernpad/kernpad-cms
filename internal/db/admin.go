package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	stdpath "path/filepath"
	"strconv"

	"modernc.org/sqlite"
)

// ErrBackupUnsupported is returned when the active backend cannot be copied by
// the application (MySQL/PostgreSQL need their native dump tools).
var ErrBackupUnsupported = errors.New("backup unsupported for this database driver")

// IsSQLite reports whether the single-file backend is active.
func (d *DB) IsSQLite() bool { return d.D.Driver == SQLite }

// SchemaVersion returns the applied migration version recorded in kp_meta.
func (d *DB) SchemaVersion(ctx context.Context) (int, error) {
	var raw string
	if err := d.QueryRowContext(ctx, `SELECT value FROM kp_meta WHERE name = 'schema_version'`).Scan(&raw); err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("schema_version %q: %w", raw, err)
	}
	return n, nil
}

// TableNames lists the Kernpad tables in the active schema.
func (d *DB) TableNames(ctx context.Context) ([]string, error) {
	var query string
	switch d.D.Driver {
	case MySQL:
		query = `SELECT table_name FROM information_schema.tables
			WHERE table_schema = DATABASE() AND table_name LIKE 'kp%' ORDER BY table_name`
	case Postgres:
		query = `SELECT tablename FROM pg_tables
			WHERE schemaname = 'public' AND tablename LIKE 'kp%' ORDER BY tablename`
	default:
		query = `SELECT name FROM sqlite_master WHERE type='table' AND name LIKE 'kp%' ORDER BY name`
	}
	rows, err := d.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// QuoteIdent quotes one identifier for the active dialect.
func (d *DB) QuoteIdent(name string) string {
	if d.D.Driver == MySQL {
		return "`" + name + "`"
	}
	return `"` + name + `"`
}

// CountRows returns SELECT COUNT(*) for one table.
func (d *DB) CountRows(ctx context.Context, table string) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+d.QuoteIdent(table)).Scan(&n)
	return n, err
}

// Optimize runs the backend-appropriate maintenance statement.
func (d *DB) Optimize(ctx context.Context) error {
	switch d.D.Driver {
	case MySQL:
		tables, err := d.TableNames(ctx)
		if err != nil {
			return err
		}
		for _, t := range tables {
			if _, err := d.ExecContext(ctx, `ANALYZE TABLE `+d.QuoteIdent(t)); err != nil {
				return err
			}
		}
		return nil
	case Postgres:
		_, err := d.ExecContext(ctx, `VACUUM (ANALYZE)`)
		return err
	default:
		if _, err := d.ExecContext(ctx, `PRAGMA optimize`); err != nil {
			return err
		}
		_, err := d.ExecContext(ctx, `VACUUM`)
		return err
	}
}

// QuickCheck verifies the connection (and SQLite file) is readable.
func (d *DB) QuickCheck(ctx context.Context) error {
	if !d.IsSQLite() {
		return d.PingContext(ctx)
	}
	var result string
	if err := d.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("quick_check: %s", result)
	}
	return nil
}

// BackupTo produces a consistent copy at path. SQLite uses VACUUM INTO so the
// copy is safe while the process keeps serving; MySQL/PostgreSQL return
// ErrBackupUnsupported and callers fall back to the native dump tools.
func (d *DB) BackupTo(ctx context.Context, path string) error {
	if !d.IsSQLite() {
		return ErrBackupUnsupported
	}
	_, err := d.ExecContext(ctx, `VACUUM INTO ?`, path)
	return err
}

// SnapshotTo creates a page-identical SQLite backup using the native online
// backup API. Unlike VACUUM INTO it preserves page numbers and freelist layout,
// so WAL frames captured after the snapshot can be replayed onto it directly.
func (d *DB) SnapshotTo(ctx context.Context, path string) error {
	if !d.IsSQLite() {
		return ErrBackupUnsupported
	}
	conn, err := d.DB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	dsn := "file:" + stdpath.ToSlash(path) + "?mode=rwc"
	return conn.Raw(func(driverConn any) error {
		backuper, ok := driverConn.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("sqlite driver does not expose the online backup API")
		}
		b, err := backuper.NewBackup(dsn)
		if err != nil {
			return err
		}
		defer b.Finish()
		for {
			done, err := b.Step(-1)
			if err != nil {
				return err
			}
			if !done {
				return nil
			}
		}
	})
}

// OpenReadOnly opens a copy for inspection without acquiring write locks.
func OpenReadOnly(path string) (*sql.DB, error) {
	return sql.Open("sqlite", path+"?mode=ro")
}
