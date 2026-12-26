package server

import (
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kernpad/internal/db"
)

// The journal is a SQLite-only, row-level change log. Second-level snapshots
// provide the base image; replaying journal rows after the snapshot's
// timestamp produces a point-in-time database. It is intentionally excluded
// from MySQL/PostgreSQL (those rely on their own binlog/WAL tooling).

var pitrJournalSkip = map[string]bool{
	"kp_pitr_changes": true, "kp_meta": true, "kp_sessions": true,
	"kp_locks": true, "kp_page_cache": true, "kp_rate_limits": true,
	"kp_search_cache": true, "kp_sqlite_sequence": true,
}

type pitrTableInfo struct {
	Name string
	Cols []pitrColumn
	PK   []string
}

type pitrColumn struct {
	Name string
	Type string
	PK   int
}

func sqliteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func sqliteLiteral(s string) string {
	return `'` + strings.ReplaceAll(s, `'`, `''`) + `'`
}

func (s *Server) sqliteJournalTables(ctx context.Context) ([]pitrTableInfo, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, n)
	}
	rows.Close()
	out := []pitrTableInfo{}
	for _, n := range names {
		if pitrJournalSkip[n] || strings.HasPrefix(n, "kp_search_fts") || strings.HasPrefix(n, "kp_content_fts") {
			continue
		}
		rs, err := s.DB.QueryContext(ctx, `PRAGMA table_info(`+sqliteIdent(n)+`)`)
		if err != nil {
			return nil, err
		}
		ti := pitrTableInfo{Name: n}
		for rs.Next() {
			var cid, notnull, pk int
			var cname, ctype string
			var dflt any
			if err := rs.Scan(&cid, &cname, &ctype, &notnull, &dflt, &pk); err != nil {
				rs.Close()
				return nil, err
			}
			ti.Cols = append(ti.Cols, pitrColumn{Name: cname, Type: strings.ToUpper(ctype), PK: pk})
			if pk > 0 {
				ti.PK = append(ti.PK, cname)
			}
		}
		rs.Close()
		out = append(out, ti)
	}
	return out, nil
}

func journalRowJSON(ti pitrTableInfo, prefix string) string {
	parts := make([]string, 0, len(ti.Cols)*2)
	for _, c := range ti.Cols {
		col := prefix + "." + sqliteIdent(c.Name)
		val := col
		if strings.Contains(c.Type, "BLOB") {
			val = `CASE WHEN typeof(` + col + `)='blob' THEN 'blobhex:'||hex(` + col + `) ELSE ` + col + ` END`
		}
		parts = append(parts, sqliteLiteral(c.Name), val)
	}
	return "json_object(" + strings.Join(parts, ",") + ")"
}

func journalPKExpr(ti pitrTableInfo, prefix string) string {
	if len(ti.PK) == 0 {
		return `json_array('__rowid__', ` + prefix + `.rowid)`
	}
	parts := make([]string, 0, len(ti.PK))
	for _, p := range ti.PK {
		parts = append(parts, prefix+"."+sqliteIdent(p))
	}
	return "json_array(" + strings.Join(parts, ",") + ")"
}

// installPITRJournal removes legacy row-level PITR triggers and initializes
// the SQLite-native WAL archive used by the PITR endpoints. The function name
// is kept for callers from v24; the active implementation is WAL frame based.
func (s *Server) installPITRJournal(ctx context.Context) error {
	if !s.DB.IsSQLite() {
		return nil
	}
	// Drop any triggers left by older releases; the WAL archive no longer
	// writes row images into kp_pitr_changes.
	trRows, err := s.DB.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='trigger' AND name LIKE 'kp_pitr_tr_%'`)
	if err == nil {
		var trs []string
		for trRows.Next() {
			var n string
			if trRows.Scan(&n) == nil {
				trs = append(trs, n)
			}
		}
		trRows.Close()
		for _, n := range trs {
			_, _ = s.DB.ExecContext(ctx, `DROP TRIGGER IF EXISTS `+sqliteIdent(n))
		}
	}
	return s.initPITRWAL(ctx)
}

func (s *Server) prunePITRJournal(ctx context.Context) {
	s.prunePITRWAL(ctx)
}

func (s *Server) pitrJournalStats(ctx context.Context) map[string]any {
	return s.pitrWALStats(ctx)
}

func (s *Server) apiPITRJournalStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.pitrJournalStats(r.Context()))
}

type pitrTargetReq struct {
	Target   string `json:"target"`
	TargetMs int64  `json:"target_ms"`
	Confirm  bool   `json:"confirm"`
}

func parsePITRTarget(req pitrTargetReq) (time.Time, error) {
	if req.TargetMs > 0 {
		ms := req.TargetMs
		if ms < 1e12 {
			ms *= 1000
		}
		return time.UnixMilli(ms), nil
	}
	t := strings.TrimSpace(req.Target)
	if t == "" {
		return time.Time{}, fmt.Errorf("请选择目标时间")
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if x, err := time.ParseInLocation(layout, t, time.Local); err == nil {
			return x, nil
		}
	}
	return time.Time{}, fmt.Errorf("目标时间格式不正确")
}

type pitrJournalStatsResult struct {
	BaseFile      string           `json:"base_file"`
	BaseTime      string           `json:"base_time"`
	TargetTime    string           `json:"target_time"`
	Changes       int              `json:"changes"`
	Applied       int              `json:"applied"`
	Tables        map[string]int   `json:"tables"`
	Preview       []map[string]any `json:"preview"`
	SkippedTables []string         `json:"skipped_tables,omitempty"`
}

func (s *Server) pitrJournalSelect(ctx context.Context, target time.Time) (pitrSecondItem, []pitrJournalRow, error) {
	if !s.DB.IsSQLite() {
		return pitrSecondItem{}, nil, fmt.Errorf("事务日志 PITR 仅支持 SQLite")
	}
	items := s.listPITRSeconds()
	var base pitrSecondItem
	found := false
	for _, it := range items {
		if it.CreatedAt.UnixMilli() <= target.UnixMilli() {
			base = it
			found = true
			break
		}
	}
	if !found {
		return base, nil, fmt.Errorf("目标时间早于最早可用快照（%s）", "无")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT seq,ts,tbl,pk,op,row_json FROM kp_pitr_changes WHERE ts > ? AND ts <= ? ORDER BY seq`,
		base.CreatedAt.UnixMilli(), target.UnixMilli())
	if err != nil {
		return base, nil, err
	}
	defer rows.Close()
	out := []pitrJournalRow{}
	for rows.Next() {
		var x pitrJournalRow
		if err := rows.Scan(&x.Seq, &x.Ts, &x.Table, &x.PK, &x.Op, &x.RowJSON); err != nil {
			return base, nil, err
		}
		out = append(out, x)
	}
	return base, out, rows.Err()
}

type pitrJournalRow struct {
	Seq     int64
	Ts      int64
	Table   string
	PK      string
	Op      string
	RowJSON string
}

func decodeJournalValue(v any, blob bool) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil {
			return f
		}
		return x.String()
	case string:
		if blob && strings.HasPrefix(x, "blobhex:") {
			if b, err := hex.DecodeString(strings.TrimPrefix(x, "blobhex:")); err == nil {
				return b
			}
		}
		return x
	default:
		return v
	}
}

func applyPITRJournal(ctx context.Context, path string, rows []pitrJournalRow) (int, map[string]int, []string, error) {
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return 0, nil, nil, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return 0, nil, nil, err
	}
	applied := 0
	byTable := map[string]int{}
	skipped := []string{}
	seenSkip := map[string]bool{}
	for _, ev := range rows {
		if pitrJournalSkip[ev.Table] || strings.HasPrefix(ev.Table, "kp_search_fts") {
			continue
		}
		var exists int
		if conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, ev.Table).Scan(&exists) != nil || exists == 0 {
			if !seenSkip[ev.Table] {
				seenSkip[ev.Table] = true
				skipped = append(skipped, ev.Table)
			}
			continue
		}
		var row map[string]any
		dec := json.NewDecoder(strings.NewReader(ev.RowJSON))
		dec.UseNumber()
		if err := dec.Decode(&row); err != nil {
			return applied, byTable, skipped, fmt.Errorf("journal row seq %d: %w", ev.Seq, err)
		}
		colsRows, err := conn.QueryContext(ctx, `PRAGMA table_info(`+sqliteIdent(ev.Table)+`)`)
		if err != nil {
			return applied, byTable, skipped, err
		}
		type colInfo struct {
			name string
			blob bool
			pk   int
		}
		var cols []colInfo
		pkNames := []string{}
		for colsRows.Next() {
			var cid, notnull, pk int
			var cname, ctype string
			var dflt any
			if err := colsRows.Scan(&cid, &cname, &ctype, &notnull, &dflt, &pk); err != nil {
				colsRows.Close()
				return applied, byTable, skipped, err
			}
			cols = append(cols, colInfo{name: cname, blob: strings.Contains(strings.ToUpper(ctype), "BLOB"), pk: pk})
			if pk > 0 && pkNames != nil {
				pkNames = append(pkNames, cname)
			}
		}
		colsRows.Close()
		colByName := map[string]colInfo{}
		for _, c := range cols {
			colByName[strings.ToLower(c.name)] = c
		}
		var pk []any
		if err := json.Unmarshal([]byte(ev.PK), &pk); err != nil {
			return applied, byTable, skipped, fmt.Errorf("journal pk seq %d: %w", ev.Seq, err)
		}
		for i := range pk {
			if f, ok := pk[i].(float64); ok {
				if f == float64(int64(f)) {
					pk[i] = int64(f)
				}
			}
		}
		useRowid := false
		var rowidVal any
		if len(pk) == 2 {
			if s, ok := pk[0].(string); ok && s == "__rowid__" {
				useRowid = true
				rowidVal = pk[1]
			}
		}
		if ev.Op == "D" {
			if useRowid {
				_, _ = conn.ExecContext(ctx, `DELETE FROM `+sqliteIdent(ev.Table)+` WHERE rowid=?`, rowidVal)
			} else if len(pk) > 0 && len(pkNames) >= len(pk) {
				where := make([]string, 0, len(pk))
				args := make([]any, 0, len(pk))
				for i := 0; i < len(pk); i++ {
					where = append(where, sqliteIdent(pkNames[i])+"=?")
					args = append(args, pk[i])
				}
				if len(where) == len(pk) {
					_, _ = conn.ExecContext(ctx, `DELETE FROM `+sqliteIdent(ev.Table)+` WHERE `+strings.Join(where, " AND "), args...)
				}
			}
			applied++
			byTable[ev.Table]++
			continue
		}
		// INSERT or UPDATE: build the full row from the newest image.
		names := []string{}
		vals := []any{}
		for k, v := range row {
			ci, ok := colByName[strings.ToLower(k)]
			if !ok {
				continue
			}
			names = append(names, sqliteIdent(ci.name))
			vals = append(vals, decodeJournalValue(v, ci.blob))
		}
		if len(names) == 0 {
			continue
		}
		ph := make([]string, len(names))
		for i := range ph {
			ph[i] = "?"
		}
		if useRowid {
			_, _ = conn.ExecContext(ctx, `DELETE FROM `+sqliteIdent(ev.Table)+` WHERE rowid=?`, rowidVal)
		}
		q := `INSERT OR REPLACE INTO ` + sqliteIdent(ev.Table) + ` (` + strings.Join(names, ",") + `) VALUES (` + strings.Join(ph, ",") + `)`
		if _, err := conn.ExecContext(ctx, q, vals...); err != nil {
			return applied, byTable, skipped, fmt.Errorf("journal apply seq %d on %s: %w", ev.Seq, ev.Table, err)
		}
		applied++
		byTable[ev.Table]++
	}
	return applied, byTable, skipped, nil
}

func (s *Server) buildPITRTemp(ctx context.Context, target time.Time) (pitrJournalStatsResult, string, []pitrJournalRow, error) {
	stats, tmpPath, err := s.buildPITRWalTemp(ctx, target)
	return stats, tmpPath, nil, err
}

func copyFileSimple(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o600)
}

func (s *Server) apiPITRJournalPreview(w http.ResponseWriter, r *http.Request) {
	var req pitrTargetReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	target, err := parsePITRTarget(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_target", err.Error())
		return
	}
	stats, tmpPath, _, err := s.buildPITRTemp(r.Context(), target)
	if err != nil {
		writeError(w, http.StatusBadRequest, "pitr_preview_failed", err.Error())
		return
	}
	_ = os.Remove(tmpPath)
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) apiPITRJournalRestore(w http.ResponseWriter, r *http.Request) {
	var req pitrTargetReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "confirm_required", "请先预览并确认回滚")
		return
	}
	target, err := parsePITRTarget(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_target", err.Error())
		return
	}
	s.restoreMu.Lock()
	defer s.restoreMu.Unlock()
	stats, tmpPath, _, err := s.buildPITRTemp(r.Context(), target)
	if err != nil {
		writeError(w, http.StatusBadRequest, "pitr_restore_failed", err.Error())
		return
	}
	defer os.Remove(tmpPath)
	dumpPath := filepath.Join(s.Cfg.DataDir, ".pitr-journal-"+time.Now().Format("20060102-150405.000")+".kpjson")
	defer os.Remove(dumpPath)
	f, err := os.Create(dumpPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "restore_failed", err.Error())
		return
	}
	gz := gzip.NewWriter(f)
	derr := db.DumpSQLiteFile(r.Context(), tmpPath, gz)
	cerr := gz.Close()
	ferr := f.Close()
	if derr == nil && cerr != nil {
		derr = cerr
	}
	if derr == nil && ferr != nil {
		derr = ferr
	}
	if derr != nil {
		writeError(w, http.StatusBadRequest, "bad_snapshot", derr.Error())
		return
	}
	name := "pitr-journal-" + target.Format("20060102-150405")
	res, status, code, msg := s.restoreLogicalFile(r.Context(), dumpPath, name, restoreResult{})
	if code != "" {
		writeError(w, status, code, msg)
		return
	}
	s.reloadAfterHotRestore(r.Context())
	_ = s.installPITRJournal(context.Background())
	s.audit(r, "ops.pitr_journal_restore", "pitr", name, "已回滚至 "+target.Format("2006-01-02 15:04:05"))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "stats": stats, "restore": res})
}

func (s *Server) apiPITRJournalRun(w http.ResponseWriter, r *http.Request) {
	if !s.DB.IsSQLite() {
		writeError(w, http.StatusBadRequest, "not_supported", "事务日志 PITR 仅支持 SQLite")
		return
	}
	if err := s.capturePITRWAL(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "wal_capture_failed", err.Error())
		return
	}
	s.prunePITRJournal(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "stats": s.pitrJournalStats(r.Context())})
}
