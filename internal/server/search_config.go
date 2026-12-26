package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
)

// searchConfigPublicRoutes registers unauthenticated search and deployment status endpoints.
func (s *Server) searchConfigPublicRoutes(api chi.Router) {
	api.Get("/market/center/entries/{id}/screenshot", s.handleMarketEntryImage)
}

// searchConfigRoutes registers authenticated search and leader election endpoints: leader election
// status, theme i18n audit, revision merge, market screenshot upload and
// payout ledger, Chinese full-text index setup.
func (s *Server) searchConfigRoutes(priv chi.Router) {
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/leader", s.apiLeaderStatus)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/search/chinese-index", s.apiChineseIndexStatus)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/search/chinese-index", s.apiChineseIndexApply)
	priv.With(s.RequirePerm(auth.PermThemeManage)).Get("/themes/{id}/i18n-check", s.apiThemeI18nCheck)
	priv.Post("/content/{id}/revisions/merge", s.apiRevisionMerge)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/market/center/admin/entries/{id}/screenshot", s.apiMarketScreenshotUpload)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/market/center/admin/payouts", s.apiMarketPayoutsList)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/market/center/admin/payouts", s.apiMarketPayoutCreate)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/market/center/admin/payouts/{id}/settle", s.apiMarketPayoutSettle)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Delete("/market/center/admin/payouts/{id}", s.apiMarketPayoutDelete)
	priv.Get("/search/config", s.apiSearchConfig)
}

func (s *Server) searchConfigHandler(w http.ResponseWriter, r *http.Request) {
	s.apiSearchConfig(w, r)
}

func (s *Server) apiSearchConfig(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Settings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"mysql_ngram": st["search.mysql_ngram"] == "1",
		"pg_trgm":     st["search.pg_trgm"] == "1",
	})
}
