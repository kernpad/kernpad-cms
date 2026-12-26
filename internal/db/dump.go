package db

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

// The logical dump format is a portable JSON document used for MySQL and
// PostgreSQL backups (SQLite keeps using VACUUM INTO). It contains every kp_*
// table with column names and typed cell values so the data can be restored by
// the same binary without mysqldump/pg_dump being installed.
const DumpFormat = "kernpad-logical-1"

type DumpTable struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

type Dump struct {
	Format        string      `json:"format"`
	Driver        string      `json:"driver"`
	SchemaVersion int         `json:"schema_version"`
	CreatedAt     time.Time   `json:"created_at"`
	Tables        []DumpTable `json:"tables"`
}

// restoreOrder lists parents before children. Unknown tables are appended
// alphabetically so a future migration never silently drops data.
var restoreOrder = []string{
	"kp_meta", "kp_settings", "kp_users", "kp_sessions", "kp_login_attempts",
	"kp_login_challenge", "kp_totp_recovery", "kp_password_reset",
	"kp_taxonomy", "kp_content", "kp_content_taxonomy", "kp_revisions",
	"kp_slug_history", "kp_media", "kp_media_refs", "kp_search_index",
	"kp_comments", "kp_audit", "kp_jobs", "kp_plugins", "kp_notifications",
	"kp_api_token", "kp_webhook", "kp_webhook_delivery",
}

func orderedTables(names []string) []string {
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		seen[n] = true
	}
	for _, n := range restoreOrder {
		if seen[n] {
			out = append(out, n)
			delete(seen, n)
		}
	}
	rest := make([]string, 0, len(seen))
	for n := range seen {
		rest = append(rest, n)
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// isDerivedFTS reports SQLite FTS5 virtual/shadow tables. They are rebuilt
// automatically from kp_search_index through triggers and must never be dumped
// or cleared directly (doing so corrupts the virtual table on restore).
func isDerivedFTS(name string) bool {
	return name == "kp_search_fts" || strings.HasPrefix(name, "kp_search_fts_")
}

// DumpTo writes a portable logical dump as JSON.
func (d *DB) DumpTo(ctx context.Context, w io.Writer) error {
	ver, err := d.SchemaVersion(ctx)
	if err != nil {
		return err
	}
	tables, err := d.TableNames(ctx)
	if err != nil {
		return err
	}
	dump := Dump{
		Format:        DumpFormat,
		Driver:        string(d.D.Driver),
		SchemaVersion: ver,
		CreatedAt:     time.Now().UTC(),
	}
	for _, name := range orderedTables(tables) {
		if isDerivedFTS(name) {
			continue
		}
		rows, err := d.QueryContext(ctx, `SELECT * FROM `+d.QuoteIdent(name))
		if err != nil {
			return fmt.Errorf("dump %s: %w", name, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			rows.Close()
			return err
		}
		table := DumpTable{Name: name, Columns: cols}
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return fmt.Errorf("scan %s: %w", name, err)
			}
			row := make([]any, len(vals))
			for i, v := range vals {
				row[i] = encodeCell(v)
			}
			table.Rows = append(table.Rows, row)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		dump.Tables = append(dump.Tables, table)
	}
	enc := json.NewEncoder(w)
	return enc.Encode(dump)
}

func encodeCell(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case []byte:
		return map[string]any{"$b": hex.EncodeToString(x)}
	case time.Time:
		return map[string]any{"$t": x.UTC().Format(time.RFC3339Nano)}
	case int64, float64, bool, string:
		return x
	default:
		return fmt.Sprint(x)
	}
}

func decodeCell(v any) (any, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case map[string]any:
		if raw, ok := x["$b"].(string); ok {
			b, err := hex.DecodeString(raw)
			if err != nil {
				return nil, fmt.Errorf("bad blob: %w", err)
			}
			return b, nil
		}
		if raw, ok := x["$t"].(string); ok {
			t, err := time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				return nil, fmt.Errorf("bad time: %w", err)
			}
			return t, nil
		}
		return nil, errors.New("unknown cell tag")
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n, nil
		}
		f, err := x.Float64()
		if err != nil {
			return nil, err
		}
		return f, nil
	default:
		return v, nil
	}
}

// RestoreFrom replaces the live data with a logical dump. It refuses dumps
// produced by another driver or schema version, so a failed restore can only
// be caused by environment problems, never by a silent schema mismatch.
func (d *DB) RestoreFrom(ctx context.Context, r io.Reader) (*Dump, error) {
	return d.restoreFrom(ctx, r, false)
}

// RestoreFromMigration imports a logical dump produced by another supported
// database driver (SQLite/MySQL/PostgreSQL) into the current database. The
// dump must have the same schema version and every table must already exist in
// the target database after its migrations have run.
func (d *DB) RestoreFromMigration(ctx context.Context, r io.Reader) (*Dump, error) {
	return d.restoreFrom(ctx, r, true)
}

func (d *DB) restoreFrom(ctx context.Context, r io.Reader, allowCrossDriver bool) (*Dump, error) {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	var dump Dump
	if err := dec.Decode(&dump); err != nil {
		return nil, fmt.Errorf("读取备份文件失败：%w", err)
	}
	if dump.Format != DumpFormat {
		return nil, fmt.Errorf("不是 Kernpad 逻辑备份（format=%q）", dump.Format)
	}
	if dump.Driver != string(d.D.Driver) && !allowCrossDriver {
		return nil, fmt.Errorf("备份来自 %s，当前数据库是 %s；跨数据库请先用导出/导入迁移内容", dump.Driver, d.D.Driver)
	}
	ver, err := d.SchemaVersion(ctx)
	if err != nil {
		return nil, err
	}
	if dump.SchemaVersion > ver {
		return nil, fmt.Errorf("备份来自更新版本（结构版本 %d > 当前 %d），请先升级 Kernpad 再恢复", dump.SchemaVersion, ver)
	}
	olderSchema := dump.SchemaVersion < ver
	if olderSchema && !allowCrossDriver {
		return nil, fmt.Errorf("备份结构版本 %d 低于当前 %d，请使用跨数据库迁移导入（管理后台的整站/逻辑恢复）以自动升级结构", dump.SchemaVersion, ver)
	}
	tables := make([]DumpTable, 0, len(dump.Tables))
	for _, t := range dump.Tables {
		if !isDerivedFTS(t.Name) {
			tables = append(tables, t)
		}
	}
	dump.Tables = tables
	if len(dump.Tables) == 0 {
		return nil, errors.New("备份不包含任何数据表")
	}
	names := make([]string, 0, len(dump.Tables))
	for _, t := range dump.Tables {
		names = append(names, t.Name)
	}
	if allowCrossDriver {
		existing, err := d.TableNames(ctx)
		if err != nil {
			return nil, err
		}
		have := make(map[string]bool, len(existing))
		for _, n := range existing {
			have[n] = true
		}
		for _, t := range dump.Tables {
			if !have[t.Name] {
				return nil, fmt.Errorf("目标数据库缺少表 %s，请先升级目标数据库版本", t.Name)
			}
		}
		if olderSchema {
			// Upgrading an older dump: clear every current table (including
			// tables introduced after the dump) and fill new columns with
			// their schema defaults.
			filtered := make([]string, 0, len(existing))
			for _, n := range existing {
				if !isDerivedFTS(n) {
					filtered = append(filtered, n)
				}
			}
			names = orderedTables(filtered)
		}
	}

	conn, err := d.DB.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if olderSchema {
		for ti := range dump.Tables {
			t := &dump.Tables[ti]
			rows, err := conn.QueryContext(ctx, `SELECT * FROM `+d.QuoteIdent(t.Name)+` WHERE 1=0`)
			if err != nil {
				return nil, fmt.Errorf("读取目标表 %s 结构失败：%w", t.Name, err)
			}
			targetCols, err := rows.Columns()
			rows.Close()
			if err != nil {
				return nil, err
			}
			have := make(map[string]string, len(targetCols))
			for _, c := range targetCols {
				have[strings.ToLower(c)] = c
			}
			keep := make([]int, 0, len(t.Columns))
			cols := make([]string, 0, len(t.Columns))
			for i, c := range t.Columns {
				if actual, ok := have[strings.ToLower(c)]; ok {
					keep = append(keep, i)
					cols = append(cols, actual)
				}
			}
			if len(t.Rows) > 0 && len(cols) == 0 {
				return nil, fmt.Errorf("备份表 %s 的列与目标结构完全不兼容", t.Name)
			}
			if len(cols) != len(t.Columns) {
				newRows := make([][]any, len(t.Rows))
				for ri, row := range t.Rows {
					nr := make([]any, len(keep))
					for k, idx := range keep {
						if idx < len(row) {
							nr[k] = row[idx]
						}
					}
					newRows[ri] = nr
				}
				t.Columns = cols
				t.Rows = newRows
			}
		}
	}

	switch d.D.Driver {
	case MySQL:
		if _, err := conn.ExecContext(ctx, `SET FOREIGN_KEY_CHECKS=0`); err != nil {
			return nil, err
		}
		defer conn.ExecContext(context.Background(), `SET FOREIGN_KEY_CHECKS=1`)
	case SQLite:
		if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
			return nil, err
		}
		defer conn.ExecContext(context.Background(), `PRAGMA foreign_keys=ON`)
	}

	// Clear and re-insert everything inside ONE transaction. Readers keep seeing
	// the old committed snapshot until COMMIT and a bad row rolls the whole
	// restore back. Avoid MySQL TRUNCATE here: DDL implicitly commits and would
	// expose an empty database between statements.
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	switch d.D.Driver {
	case Postgres:
		quoted := make([]string, len(names))
		for i, n := range names {
			quoted[i] = d.QuoteIdent(n)
		}
		if _, err := tx.ExecContext(ctx, `TRUNCATE TABLE `+strings.Join(quoted, ",")+` RESTART IDENTITY CASCADE`); err != nil {
			return nil, fmt.Errorf("清空数据表失败：%w", err)
		}
	default:
		for i := len(names) - 1; i >= 0; i-- {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+d.QuoteIdent(names[i])); err != nil {
				return nil, fmt.Errorf("清空 %s 失败：%w", names[i], err)
			}
		}
	}
	for _, table := range dump.Tables {
		if len(table.Rows) == 0 {
			continue
		}
		if len(table.Columns) == 0 {
			return nil, fmt.Errorf("表 %s 缺少列定义", table.Name)
		}
		ph := make([]string, len(table.Columns))
		for i := range ph {
			ph[i] = "?"
		}
		stmt := `INSERT INTO ` + d.QuoteIdent(table.Name) + ` (` + quoteList(d, table.Columns) + `) VALUES (` + strings.Join(ph, ",") + `)`
		stmt = d.D.Rebind(stmt)
		for rowIdx, row := range table.Rows {
			if len(row) != len(table.Columns) {
				return nil, fmt.Errorf("表 %s 第 %d 行列数不匹配", table.Name, rowIdx+1)
			}
			args := make([]any, len(row))
			for i, cell := range row {
				v, err := decodeCell(cell)
				if err != nil {
					return nil, fmt.Errorf("表 %s 第 %d 行第 %d 列：%w", table.Name, rowIdx+1, i+1, err)
				}
				args[i] = v
			}
			if _, err := tx.ExecContext(ctx, stmt, args...); err != nil {
				return nil, fmt.Errorf("写入 %s 失败：%w", table.Name, err)
			}
		}
	}
	if olderSchema {
		// The target database is already at the current schema; keep its
		// migration marker so the next startup does not replay migrations.
		stmt := d.D.Rebind(`UPDATE kp_meta SET value = ? WHERE name = 'schema_version'`)
		if _, err := tx.ExecContext(ctx, stmt, fmt.Sprint(ver)); err != nil {
			return nil, fmt.Errorf("更新结构版本失败：%w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &dump, nil
}

func quoteList(d *DB, cols []string) string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = d.QuoteIdent(c)
	}
	return strings.Join(out, ",")
}

// RestoreFromFile is a convenience helper used by the CLI/tests.
func (d *DB) RestoreFromFile(ctx context.Context, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = d.RestoreFrom(ctx, f)
	return err
}

// DumpSQLiteFile dumps a SQLite database file without migrating it. It is used
// by full-site bundle restores to convert a SQLite snapshot into a logical dump
// for a MySQL/PostgreSQL target.
func DumpSQLiteFile(ctx context.Context, path string, w io.Writer) error {
	conn, err := sql.Open("sqlite", "file:"+path+"?mode=ro&immutable=1")
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	if err := conn.PingContext(ctx); err != nil {
		return err
	}
	d := &DB{DB: conn, D: Dialect{Driver: SQLite}}
	return d.DumpTo(ctx, w)
}
