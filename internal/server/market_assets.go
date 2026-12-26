package server

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/ids"
	"kernpad/internal/store"
)

type marketPayout struct {
	ID          string `json:"id"`
	EntryID     string `json:"entry_id"`
	PublisherID string `json:"publisher_id"`
	Period      string `json:"period"`
	GrossCents  int64  `json:"gross_cents"`
	FeeCents    int64  `json:"fee_cents"`
	NetCents    int64  `json:"net_cents"`
	Currency    string `json:"currency"`
	Status      string `json:"status"`
	Note        string `json:"note"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
	SettledAt   string `json:"settled_at"`
}

func (s *Server) marketScreenshotDir() string {
	return s.Cfg.DataDir + string(filepath.Separator) + "market-screenshots"
}

func (s *Server) marketScreenshotPath(id, ext string) string {
	return filepath.Join(s.marketScreenshotDir(), id+ext)
}

// handleMarketEntryImage serves an uploaded marketplace screenshot. When no
// uploaded file exists it redirects to the generated SVG preview so public
// cards always render something useful.
func (s *Server) handleMarketEntryImage(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	if id == "" || strings.ContainsAny(id, `/\`) {
		http.NotFound(w, r)
		return
	}
	e, err := s.marketEntryByID(r.Context(), id)
	if err != nil || e.Status != "active" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif"} {
		p := s.marketScreenshotPath(id, ext)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			http.ServeFile(w, r, p)
			return
		}
	}
	if meta, _ := s.marketEntryMetaByID(r.Context(), id); meta != nil && strings.HasPrefix(meta.ScreenshotURL, "http") {
		http.Redirect(w, r, meta.ScreenshotURL, http.StatusFound)
		return
	}
	http.Redirect(w, r, "/api/v1/market/center/entries/"+id+"/screenshot.svg", http.StatusFound)
}

var marketScreenshotExts = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".webp": "image/webp", ".gif": "image/gif",
}

func (s *Server) apiMarketScreenshotUpload(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	if _, err := s.marketEntryByID(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 6<<20)
	if err := r.ParseMultipartForm(6 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "bad_multipart", "请上传不超过 5MB 的截图图片")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "缺少截图文件")
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	if _, ok := marketScreenshotExts[ext]; !ok {
		writeError(w, http.StatusBadRequest, "bad_type", "仅支持 png/jpg/jpeg/webp/gif 截图")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(file, 5<<20+1))
	if err != nil || len(raw) == 0 {
		writeError(w, http.StatusBadRequest, "empty_file", "截图文件为空")
		return
	}
	if len(raw) > 5<<20 {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "截图不能超过 5MB")
		return
	}
	mime := http.DetectContentType(raw)
	allowed := map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true, "image/gif": true}
	if !allowed[mime] {
		writeError(w, http.StatusBadRequest, "bad_image", "文件内容不是受支持的图片")
		return
	}
	if err := os.MkdirAll(s.marketScreenshotDir(), 0o755); err != nil {
		storeErr(w, err)
		return
	}
	for oldExt := range marketScreenshotExts {
		_ = os.Remove(s.marketScreenshotPath(id, oldExt))
	}
	if err := os.WriteFile(s.marketScreenshotPath(id, ext), raw, 0o644); err != nil {
		storeErr(w, err)
		return
	}
	meta, _ := s.marketEntryMetaByID(r.Context(), id)
	if meta == nil {
		meta = &marketEntryMeta{EntryID: id}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if meta.CreatedAt == "" {
		meta.CreatedAt = now
	}
	shotURL := "/api/v1/market/center/entries/" + id + "/screenshot?v=" + strconv.FormatInt(time.Now().UnixNano()/1e6, 10)
	if _, err := s.Store.DB.ExecContext(r.Context(), `DELETE FROM kp_market_entry_meta WHERE entry_id = ?`, id); err != nil {
		storeErr(w, err)
		return
	}
	if _, err := s.Store.DB.ExecContext(r.Context(),
		`INSERT INTO kp_market_entry_meta (entry_id, publisher_id, screenshot_url, verified_at, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
		id, meta.PublisherID, shotURL, meta.VerifiedAt, meta.CreatedAt, now); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "market.screenshot_upload", "market", id, filepath.Base(hdr.Filename))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "screenshot_url": shotURL, "size": len(raw), "mime": mime})
}

func (s *Server) marketPayoutByID(ctx context.Context, id string) (*marketPayout, error) {
	var p marketPayout
	err := s.Store.DB.QueryRowContext(ctx,
		`SELECT id, entry_id, publisher_id, period, gross_cents, fee_cents, net_cents, currency, status, note, created_at, updated_at, settled_at
		 FROM kp_market_payouts WHERE id = ?`, id).
		Scan(&p.ID, &p.EntryID, &p.PublisherID, &p.Period, &p.GrossCents, &p.FeeCents, &p.NetCents,
			&p.Currency, &p.Status, &p.Note, &p.CreatedAt, &p.UpdatedAt, &p.SettledAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Server) apiMarketPayoutsList(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	entryID := strings.TrimSpace(r.URL.Query().Get("entry_id"))
	q := `SELECT id, entry_id, publisher_id, period, gross_cents, fee_cents, net_cents, currency, status, note, created_at, updated_at, settled_at
	      FROM kp_market_payouts WHERE 1=1`
	var args []any
	if status != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	if entryID != "" {
		q += ` AND entry_id = ?`
		args = append(args, entryID)
	}
	q += ` ORDER BY created_at DESC LIMIT 500`
	rows, err := s.Store.DB.QueryContext(r.Context(), q, args...)
	if err != nil {
		storeErr(w, err)
		return
	}
	defer rows.Close()
	items := []marketPayout{}
	var gross, fee, net int64
	for rows.Next() {
		var p marketPayout
		if err := rows.Scan(&p.ID, &p.EntryID, &p.PublisherID, &p.Period, &p.GrossCents, &p.FeeCents, &p.NetCents,
			&p.Currency, &p.Status, &p.Note, &p.CreatedAt, &p.UpdatedAt, &p.SettledAt); err != nil {
			storeErr(w, err)
			return
		}
		gross += p.GrossCents
		fee += p.FeeCents
		net += p.NetCents
		items = append(items, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": len(items),
		"gross_cents": gross, "fee_cents": fee, "net_cents": net,
	})
}

func (s *Server) apiMarketPayoutCreate(w http.ResponseWriter, r *http.Request) {
	var req marketPayout
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "请求内容不合法")
		return
	}
	req.EntryID = strings.TrimSpace(req.EntryID)
	req.PublisherID = strings.TrimSpace(req.PublisherID)
	req.Period = strings.TrimSpace(req.Period)
	req.Note = strings.TrimSpace(req.Note)
	req.Currency = strings.ToUpper(strings.TrimSpace(req.Currency))
	if req.Currency == "" {
		req.Currency = "CNY"
	}
	if len(req.Currency) > 8 || len(req.Period) > 40 || len(req.Note) > 300 {
		writeError(w, http.StatusBadRequest, "invalid_field", "字段长度超出限制")
		return
	}
	if req.Period == "" {
		req.Period = time.Now().UTC().Format("2006-01")
	}
	if req.GrossCents < 0 || req.FeeCents < 0 {
		writeError(w, http.StatusBadRequest, "invalid_amount", "金额不能为负数")
		return
	}
	if req.FeeCents > req.GrossCents {
		writeError(w, http.StatusBadRequest, "invalid_amount", "平台费不能超过毛收入")
		return
	}
	if req.EntryID != "" {
		entry, err := s.marketEntryByID(r.Context(), req.EntryID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_entry", "市场条目不存在")
			return
		}
		if req.PublisherID == "" {
			if meta, _ := s.marketEntryMetaByID(r.Context(), req.EntryID); meta != nil {
				req.PublisherID = meta.PublisherID
			}
		}
		if entry == nil {
			writeError(w, http.StatusBadRequest, "invalid_entry", "市场条目不存在")
			return
		}
	}
	if req.PublisherID != "" {
		if _, err := s.marketPublisherByID(r.Context(), req.PublisherID); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_publisher", "发布者不存在")
			return
		}
	}
	req.ID = ids.New()
	req.NetCents = req.GrossCents - req.FeeCents
	req.Status = "pending"
	req.SettledAt = ""
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.Store.DB.ExecContext(r.Context(),
		`INSERT INTO kp_market_payouts (id, entry_id, publisher_id, period, gross_cents, fee_cents, net_cents, currency, status, note, created_at, updated_at, settled_at)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		req.ID, req.EntryID, req.PublisherID, req.Period, req.GrossCents, req.FeeCents, req.NetCents,
		req.Currency, req.Status, req.Note, now, now, ""); err != nil {
		storeErr(w, err)
		return
	}
	req.CreatedAt, req.UpdatedAt = now, now
	s.audit(r, "market.payout_create", "market", req.ID, req.EntryID)
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) apiMarketPayoutSettle(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p, err := s.marketPayoutByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if p.Status == "settled" {
		writeJSON(w, http.StatusOK, p)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.Store.DB.ExecContext(r.Context(),
		`UPDATE kp_market_payouts SET status='settled', settled_at=?, updated_at=? WHERE id=?`, now, now, id); err != nil {
		storeErr(w, err)
		return
	}
	p.Status, p.SettledAt, p.UpdatedAt = "settled", now, now
	s.audit(r, "market.payout_settle", "market", id, p.EntryID)
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) apiMarketPayoutDelete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p, err := s.marketPayoutByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if p.Status == "settled" {
		writeError(w, http.StatusConflict, "already_settled", "已结算的账单不能删除")
		return
	}
	if _, err := s.Store.DB.ExecContext(r.Context(), `DELETE FROM kp_market_payouts WHERE id = ?`, id); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "market.payout_delete", "market", id, p.EntryID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
