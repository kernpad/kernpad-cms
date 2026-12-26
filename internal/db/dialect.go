package db

import (
	"fmt"
	"strings"
)

// Driver identifies the SQL backend dialect.
type Driver string

const (
	SQLite   Driver = "sqlite"
	MySQL    Driver = "mysql"
	Postgres Driver = "postgres"
)

// Dialect adapts the tiny amount of SQL that differs between SQLite, MySQL and
// PostgreSQL. Everything else in the repository is written in portable SQL with
// `?` placeholders and RFC3339 TEXT timestamps.
type Dialect struct {
	Driver Driver
}

func (d Dialect) IsSQLite() bool   { return d.Driver == "" || d.Driver == SQLite }
func (d Dialect) IsMySQL() bool    { return d.Driver == MySQL }
func (d Dialect) IsPostgres() bool { return d.Driver == Postgres }

// Rebind rewrites `?` placeholders into `$1..$n` for PostgreSQL. SQLite and
// MySQL keep `?`.
func (d Dialect) Rebind(q string) string {
	if !d.IsPostgres() {
		return q
	}
	var b strings.Builder
	b.Grow(len(q) + 8)
	n := 0
	for i := 0; i < len(q); i++ {
		if q[i] == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
			continue
		}
		b.WriteByte(q[i])
	}
	return b.String()
}

// InsertIgnore renders an "insert only if the row does not exist" statement.
// SQLite and PostgreSQL use ON CONFLICT DO NOTHING, MySQL uses INSERT IGNORE.
func (d Dialect) InsertIgnore(table string, cols ...string) string {
	ph := strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",")
	if d.IsMySQL() {
		return "INSERT IGNORE INTO " + table + "(" + strings.Join(cols, ",") + ") VALUES(" + ph + ")"
	}
	if d.IsPostgres() {
		return "INSERT INTO " + table + "(" + strings.Join(cols, ",") + ") VALUES(" + ph + ") ON CONFLICT DO NOTHING"
	}
	return "INSERT OR IGNORE INTO " + table + "(" + strings.Join(cols, ",") + ") VALUES(" + ph + ")"
}

// Upsert renders "insert, update the listed columns on conflict".
func (d Dialect) Upsert(table string, cols, conflictCols, setCols []string) string {
	ph := strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",")
	base := "INSERT INTO " + table + "(" + strings.Join(cols, ",") + ") VALUES(" + ph + ")"
	if d.IsMySQL() {
		var sets []string
		for _, c := range setCols {
			sets = append(sets, c+"=VALUES("+c+")")
		}
		return base + " ON DUPLICATE KEY UPDATE " + strings.Join(sets, ",")
	}
	var sets []string
	for _, c := range setCols {
		sets = append(sets, c+"=excluded."+c)
	}
	return base + " ON CONFLICT(" + strings.Join(conflictCols, ",") + ") DO UPDATE SET " + strings.Join(sets, ",")
}

// EqualFoldCol renders a case-insensitive comparison for a single column that
// shares the placeholder `?` in the query.
func (d Dialect) EqualFoldCol(col string) string {
	switch {
	case d.IsMySQL():
		return col + "=?"
	case d.IsPostgres():
		return "LOWER(" + col + ")=LOWER(?)"
	default:
		return col + "=? COLLATE NOCASE"
	}
}

// Bool renders a boolean literal for DDL and UPDATE statements.
func (d Dialect) Bool(v bool) string {
	if d.IsPostgres() {
		if v {
			return "TRUE"
		}
		return "FALSE"
	}
	if v {
		return "1"
	}
	return "0"
}
