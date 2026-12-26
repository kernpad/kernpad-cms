package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
)

// publicFeatureRoutes registers public and authenticated feature endpoints.
func (s *Server) publicFeatureRoutes(api chi.Router) {
	api.Get("/auth/captcha", s.apiAuthCaptcha)
	api.Get("/login/branding", s.apiLoginBranding)
	api.Get("/push/key", s.apiPushKey)
	api.Get("/market/center/index.json", s.handleMarketIndex)
	api.Get("/market/center/themes.json", s.handleMarketThemes)
	api.Get("/market/center/files/{name}", s.handleMarketFile)
	api.Get("/market/center/entries", s.apiMarketEntriesPublic)
	api.Post("/market/center/report", s.apiMarketReport)

	api.Group(func(priv chi.Router) {
		priv.Use(s.RequireAuth)
		priv.Use(s.CSRF)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/market/center/admin/entries", s.apiMarketEntriesAdmin)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/market/center/entries", s.apiMarketEntryCreate)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Put("/market/center/entries/{id}", s.apiMarketEntryUpdate)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Delete("/market/center/entries/{id}", s.apiMarketEntryDelete)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/market/center/reports", s.apiMarketReports)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/market/center/reports/{id}/resolve", s.apiMarketReportResolve)

		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/mail/templates", s.apiMailTemplatesGet)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Put("/mail/templates", s.apiMailTemplatesPut)

		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/cache/prewarm", s.apiCachePrewarm)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/cache/stats", s.apiCacheStats)

		priv.With(s.RequirePerm(auth.PermMediaManage)).Post("/media/upload-chunk", s.apiMediaChunk)
		priv.With(s.RequirePerm(auth.PermMediaManage)).Post("/media/upload-complete", s.apiMediaChunkComplete)
		priv.With(s.RequirePerm(auth.PermMediaManage)).Delete("/media/upload/{id}", s.apiMediaChunkCancel)
		priv.With(s.RequirePerm(auth.PermMediaManage)).Get("/media/upload/{id}", s.apiMediaChunkStatus)

		priv.Get("/push/subscriptions", s.apiPushSubscriptions)
		priv.Post("/push/subscribe", s.apiPushSubscribe)
		priv.Delete("/push/unsubscribe", s.apiPushUnsubscribe)
		priv.Post("/push/test", s.apiPushTest)
	})
}

func (s *Server) apiAuthCaptcha(w http.ResponseWriter, r *http.Request) {
	id, code := s.captcha.IssueCode()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "image": captchaSVG(code)})
}
