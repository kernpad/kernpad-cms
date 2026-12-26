// Package db opens the configured SQL backend and applies embedded migrations.
//
// SQLite is the default and the only backend that supports FTS5, file backups
// and VACUUM. MySQL and PostgreSQL share the same store code through the
// Dialect helpers in dialect.go.
package db

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"kernpad/internal/metrics"
)

//go:embed migrations/*/*.sql
var migrationFS embed.FS

// DB wraps *sql.DB and rebinds placeholders for the active dialect. Store and
// server code keep calling ExecContext/QueryContext/QueryRowContext as usual.
type DB struct {
	*sql.DB
	D Dialect
}

func (b *DB) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	start := time.Now()
	res, err := b.DB.ExecContext(ctx, b.D.Rebind(q), args...)
	metrics.ObserveDBQuery(string(b.D.Driver), "exec", q, time.Since(start))
	return res, err
}

func (b *DB) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	start := time.Now()
	rows, err := b.DB.QueryContext(ctx, b.D.Rebind(q), args...)
	metrics.ObserveDBQuery(string(b.D.Driver), "query", q, time.Since(start))
	return rows, err
}

func (b *DB) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	start := time.Now()
	row := b.DB.QueryRowContext(ctx, b.D.Rebind(q), args...)
	metrics.ObserveDBQuery(string(b.D.Driver), "query_row", q, time.Since(start))
	return row
}

func (b *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*Tx, error) {
	tx, err := b.DB.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &Tx{Tx: tx, d: b.D}, nil
}

// Tx mirrors *sql.Tx with placeholder rebinding.
type Tx struct {
	*sql.Tx
	d Dialect
}

func (t *Tx) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	start := time.Now()
	res, err := t.Tx.ExecContext(ctx, t.d.Rebind(q), args...)
	metrics.ObserveDBQuery(string(t.d.Driver), "tx_exec", q, time.Since(start))
	return res, err
}

func (t *Tx) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	start := time.Now()
	rows, err := t.Tx.QueryContext(ctx, t.d.Rebind(q), args...)
	metrics.ObserveDBQuery(string(t.d.Driver), "tx_query", q, time.Since(start))
	return rows, err
}

func (t *Tx) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	start := time.Now()
	row := t.Tx.QueryRowContext(ctx, t.d.Rebind(q), args...)
	metrics.ObserveDBQuery(string(t.d.Driver), "tx_query_row", q, time.Since(start))
	return row
}

// ParseDriver normalises the configured driver name.
func ParseDriver(s string) (Driver, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "sqlite", "sqlite3":
		return SQLite, nil
	case "mysql", "mariadb":
		return MySQL, nil
	case "postgres", "postgresql", "pgx":
		return Postgres, nil
	default:
		return "", fmt.Errorf("unsupported db_driver %q (use sqlite, mysql or postgres)", s)
	}
}

// Open connects to the configured backend and applies pending migrations.
// For SQLite, path is used (dsn ignored). For MySQL/PostgreSQL, dsn must be a
// driver DSN, e.g. "kernpad:secret@tcp(127.0.0.1:3306)/kernpad?parseTime=false"
// or "postgres://kernpad:secret@127.0.0.1:5432/kernpad?sslmode=disable".
func Open(driver Driver, path, dsn string) (*DB, error) {
	d := Dialect{Driver: driver}
	var (
		sqlDB *sql.DB
		err   error
	)
	switch driver {
	case SQLite:
		sqlDB, err = openSQLite(path)
	case MySQL:
		if dsn == "" {
			return nil, fmt.Errorf("mysql requires db_dsn")
		}
		sqlDB, err = sql.Open("mysql", ensureMySQLParams(dsn))
	case Postgres:
		if dsn == "" {
			return nil, fmt.Errorf("postgres requires db_dsn")
		}
		sqlDB, err = sql.Open("pgx", dsn)
	default:
		return nil, fmt.Errorf("unsupported driver %q", driver)
	}
	if err != nil {
		return nil, err
	}
	if driver == SQLite {
		sqlDB.SetMaxOpenConns(4)
		sqlDB.SetMaxIdleConns(2)
	} else {
		sqlDB.SetMaxOpenConns(16)
		sqlDB.SetMaxIdleConns(4)
	}
	sqlDB.SetConnMaxLifetime(time.Hour)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("ping %s: %w", driver, err)
	}
	wrapped := &DB{DB: sqlDB, D: d}
	if err := wrapped.migrate(ctx); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return wrapped, nil
}

func openSQLite(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create database dir: %w", err)
	}
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	// WAL frame archiving (PITR) owns checkpointing in the server process;
	// automatic checkpoints would reset the WAL before frames are archived.
	q.Add("_pragma", "wal_autocheckpoint(0)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(NORMAL)")
	dsn := "file:" + filepath.ToSlash(path) + "?" + q.Encode()
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	return conn, nil
}

// ensureMySQLParams keeps the connection usable with the driver defaults we
// rely on: utf8mb4, no client-side time parsing (timestamps are TEXT).
func ensureMySQLParams(dsn string) string {
	if strings.Contains(dsn, "?") {
		if !strings.Contains(dsn, "charset=") {
			dsn += "&charset=utf8mb4"
		}
		return dsn
	}
	return dsn + "?charset=utf8mb4&parseTime=false&multiStatements=true&loc=UTC"
}

func (b *DB) migrationDir() string {
	switch b.D.Driver {
	case MySQL:
		return "migrations/mysql"
	case Postgres:
		return "migrations/postgres"
	default:
		return "migrations/sqlite"
	}
}

func (b *DB) migrate(ctx context.Context) error {
	meta := `CREATE TABLE IF NOT EXISTS kp_meta (name VARCHAR(64) PRIMARY KEY, value TEXT NOT NULL)`
	if b.D.IsSQLite() {
		meta = `CREATE TABLE IF NOT EXISTS kp_meta (name TEXT PRIMARY KEY, value TEXT NOT NULL)`
	}
	if _, err := b.ExecContext(ctx, meta); err != nil {
		return fmt.Errorf("create meta table: %w", err)
	}
	// Older SQLite databases used "key" (a reserved word in MySQL); rename in
	// place so the same queries work on every backend.
	if _, err := b.ExecContext(ctx, `SELECT name FROM kp_meta LIMIT 1`); err != nil {
		if _, renameErr := b.ExecContext(ctx, `ALTER TABLE kp_meta RENAME COLUMN key TO name`); renameErr != nil {
			// PostgreSQL/MySQL uses double quotes/backticks for the legacy name.
			if _, qErr := b.ExecContext(ctx, `ALTER TABLE kp_meta RENAME COLUMN "key" TO name`); qErr != nil {
				if _, bErr := b.ExecContext(ctx, "ALTER TABLE kp_meta RENAME COLUMN `key` TO name"); bErr != nil {
					return fmt.Errorf("rename kp_meta.key: %w", err)
				}
			}
		}
	}
	// MySQL and PostgreSQL are shared by every replica in an HA deployment.
	// Serialize schema setup across processes so two replicas starting at the
	// same time cannot both try to add the same column or create the same table.
	release, err := b.lockMigrations(ctx)
	if err != nil {
		return err
	}
	defer release()
	var current int
	_ = b.QueryRowContext(ctx, `SELECT value FROM kp_meta WHERE name = 'schema_version'`).Scan(&current)

	dir := b.migrationDir()
	entries, err := fs.ReadDir(migrationFS, dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	upsert := b.D.Upsert("kp_meta", []string{"name", "value"}, []string{"name"}, []string{"value"})

	for _, name := range names {
		ver, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
		if err != nil {
			return fmt.Errorf("bad migration name %q: %w", name, err)
		}
		if ver <= current {
			continue
		}
		body, err := migrationFS.ReadFile(dir + "/" + name)
		if err != nil {
			return err
		}
		// Editors on Windows sometimes save SQL files with a UTF-8 BOM.
		// MySQL/PostgreSQL reject it as syntax noise at the start of a statement.
		body = bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
		tx, err := b.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if b.D.IsSQLite() {
			// SQLite migrations contain trigger bodies, so the whole file must
			// be executed by the engine in one call.
			if _, err := tx.ExecContext(ctx, string(body)); err != nil {
				tx.Rollback()
				return fmt.Errorf("apply migration %s: %w", name, err)
			}
		} else {
			for _, stmt := range splitStatements(string(body)) {
				if _, err := tx.ExecContext(ctx, stmt); err != nil {
					tx.Rollback()
					return fmt.Errorf("apply migration %s: %w", name, err)
				}
			}
		}
		if _, err := tx.ExecContext(ctx, upsert, "schema_version", strconv.Itoa(ver)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	b.backfillI18n(ctx)
	return nil
}

// lockMigrations takes a database-scoped advisory lock for the duration of
// migrations. SQLite is single-process, so it needs no lock. The shared
// MySQL/PostgreSQL connection keeps the lock on the same session that runs it.
func (b *DB) lockMigrations(ctx context.Context) (func(), error) {
	if b.D.IsSQLite() {
		return func() {}, nil
	}
	conn, err := b.DB.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire migration connection: %w", err)
	}
	const lockName = "kernpad_schema_migrate"
	switch b.D.Driver {
	case MySQL:
		var got sql.NullInt64
		if err := conn.QueryRowContext(ctx, b.D.Rebind("SELECT GET_LOCK(?, 60)"), lockName).Scan(&got); err != nil {
			conn.Close()
			return nil, fmt.Errorf("acquire migration lock: %w", err)
		}
		if !got.Valid || got.Int64 != 1 {
			conn.Close()
			return nil, fmt.Errorf("acquire migration lock: timeout")
		}
		return func() {
			_, _ = conn.ExecContext(context.Background(), b.D.Rebind("SELECT RELEASE_LOCK(?)"), lockName)
			_ = conn.Close()
		}, nil
	case Postgres:
		if _, err := conn.ExecContext(ctx, b.D.Rebind("SELECT pg_advisory_lock(hashtext(?))"), lockName); err != nil {
			conn.Close()
			return nil, fmt.Errorf("acquire migration lock: %w", err)
		}
		return func() {
			_, _ = conn.ExecContext(context.Background(), b.D.Rebind("SELECT pg_advisory_unlock(hashtext(?))"), lockName)
			_ = conn.Close()
		}, nil
	default:
		_ = conn.Close()
		return func() {}, nil
	}
}

// splitStatements splits a migration file on semicolons outside quotes and
// comments. MySQL/PostgreSQL migrations never contain trigger bodies.
// backfillI18n fills language/group columns for rows created before 0014.
func (b *DB) backfillI18n(ctx context.Context) {
	_, _ = b.ExecContext(ctx, "UPDATE kp_content SET lang='zh-CN' WHERE lang IS NULL OR lang=''")
	_, _ = b.ExecContext(ctx, "UPDATE kp_content SET group_id=id WHERE group_id IS NULL OR group_id=''")
}

func splitStatements(body string) []string {
	var out []string
	var cur strings.Builder
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c == '\'' || c == '"' || c == '`' {
			quote := c
			cur.WriteByte(c)
			for i++; i < len(body); i++ {
				cur.WriteByte(body[i])
				if body[i] == quote {
					break
				}
			}
			continue
		}
		if c == '-' && i+1 < len(body) && body[i+1] == '-' {
			for ; i < len(body) && body[i] != '\n'; i++ {
			}
			cur.WriteByte('\n')
			continue
		}
		if c == ';' {
			if s := strings.TrimSpace(cur.String()); s != "" {
				out = append(out, s)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

// SchemaVersion reports the currently applied migration number.
func SchemaVersion(ctx context.Context, conn *DB) int {
	var v string
	_ = conn.QueryRowContext(ctx, `SELECT value FROM kp_meta WHERE name = 'schema_version'`).Scan(&v)
	n, _ := strconv.Atoi(v)
	return n
}
