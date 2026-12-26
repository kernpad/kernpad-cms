package server

import (
	"net/http"
	"time"

	"kernpad/internal/store"
)

// apiScanLinks queues a full internal link scan.
func (s *Server) apiScanLinks(w http.ResponseWriter, r *http.Request) {
	job, err := s.Store.CreateJob(r.Context(), "site.scanlinks", map[string]any{"base": s.siteURL(r)}, time.Now())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "job_id": job.ID})
}

// apiLinkReport returns the newest probe per URL, broken links first.
func (s *Server) apiLinkReport(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.LinkReport(r.Context(), 500)
	if err != nil {
		storeErr(w, err)
		return
	}
	broken := 0
	out := make([]store.LinkCheck, 0, len(items))
	for _, it := range items {
		if !it.OK {
			broken++
			out = append(out, it)
		}
	}
	for _, it := range items {
		if it.OK {
			out = append(out, it)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": len(items), "broken": broken})
}

// apiClearLinkReport deletes stored probe results.
func (s *Server) apiClearLinkReport(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.ClearLinkChecks(r.Context()); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
