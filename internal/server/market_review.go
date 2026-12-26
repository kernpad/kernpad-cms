package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// apiMarketEntrySubmit moves a draft/pending market entry into the review queue.
func (s *Server) apiMarketEntrySubmit(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.marketEntryByID(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	if _, err := s.Store.DB.ExecContext(r.Context(),
		"UPDATE kp_market_entries SET status = 'pending', updated_at = ? WHERE id = ?", time.Now().UTC().Format(time.RFC3339), id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.audit(r, "market.entry_submit", "market", id, "提交市场条目审核")
	e, err := s.marketEntryByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

// apiMarketEntryReview approves or rejects a pending market entry.
func (s *Server) apiMarketEntryReview(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	e, err := s.marketEntryByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	var req struct {
		Approve bool   `json:"approve"`
		Note    string `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if e.Status == "active" && req.Approve {
		writeJSON(w, http.StatusOK, e)
		return
	}
	next := "rejected"
	if req.Approve {
		next = "active"
	}
	if _, err := s.Store.DB.ExecContext(r.Context(),
		"UPDATE kp_market_entries SET status = ?, updated_at = ? WHERE id = ?", next, time.Now().UTC().Format(time.RFC3339), id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	detail := "审核结果：" + next
	if strings.TrimSpace(req.Note) != "" {
		detail += "；备注：" + strings.TrimSpace(req.Note)
	}
	s.audit(r, "market.entry_review", "market", id, detail)
	e, err = s.marketEntryByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

// apiMarketReviewQueue lists entries waiting for operator approval.
func (s *Server) apiMarketReviewQueue(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.DB.QueryContext(r.Context(),
		`SELECT id, kind, name, version, description, author, package_url, file, sha256, downloads, status, created_at, updated_at
		 FROM kp_market_entries WHERE status = 'pending' ORDER BY created_at ASC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	items := []marketEntry{}
	for rows.Next() {
		var e marketEntry
		if err := rows.Scan(&e.ID, &e.Kind, &e.Name, &e.Version, &e.Description, &e.Author,
			&e.PackageURL, &e.File, &e.SHA256, &e.Downloads, &e.Status, &e.CreatedAt, &e.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		items = append(items, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
