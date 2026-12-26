// Package server wires the HTTP layer: admin API, public site and static assets.
package server

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/config"
	"kernpad/internal/db"
	"kernpad/internal/media"
	"kernpad/internal/metrics"
	"kernpad/internal/plugin"
	"kernpad/internal/redisproto"
	"kernpad/internal/render"
	"kernpad/internal/store"
	"kernpad/internal/theme"
)

const (
	SessionCookie = "kp_session"
	CSRFCookie    = "kp_csrf"
	SessionTTL    = 7 * 24 * time.Hour
)

// Server holds everything the HTTP handlers need.
type Server struct {
	Cfg     *config.Config
	DB      *db.DB
	Store   *store.Store
	Themes  *theme.Set
	Landing *render.LandingSet
	Render  *render.Renderer
	Plugins *plugin.Manager
	Logger  *slog.Logger

	AdminFS fs.FS
	BrandFS fs.FS
	ThemeFS fs.FS

	Version   string
	StartedAt time.Time

	// LogRing returns recent log lines for the operations screen.
	LogRing func() []string

	limiter   *keyLimiter
	aiLimiter *aiRateLimiter
	alertLast time.Time

	smokeToken string

	passkeyMgr *auth.PasskeyManager

	maintenanceState maintenanceState

	stats           *StatsRecorder
	captcha         *captchaStore
	pageCache       *pageCache
	redisMu         sync.Mutex
	redisClientConn *redisproto.Client
	redisSig        string
	handler         http.Handler
	router          *chi.Mux
	once            sync.Once

	// restoreMu serialises database swaps triggered by /ops/restore.
	restoreMu sync.Mutex

	// Native WAL PITR archive state; guarded by pitrWALMu.
	pitrWALMu sync.Mutex
	pitrWAL   *pitrWALState
	// WAL archive off-site mirror status; guarded by pitrMirrorMu.
	pitrMirrorMu    sync.Mutex
	pitrMirrorSeen  map[string]string
	pitrMirrorAt    time.Time
	pitrMirrorErr   string
	pitrMirrorCount int

	// auto-update background run state
	autoMu      sync.Mutex
	autoRunMu   sync.Mutex
	autoRunning bool
	autoState   AutoUpdateState

	// Alert state (in-memory transition tracking)
	alertMu       sync.Mutex
	alertStates   map[string]string
	alertHealthMu sync.Mutex
	alertHealth   []alertChannelResult

	// Reliability history (queue backlog trend)
	backlogMu     sync.Mutex
	backlogPoints []backlogPoint
	backlogLastAt time.Time

	// Optional leader election and WAF state
	leaderRun *leaderRuntime
	wafMu     sync.Mutex
	wafBans   map[string]time.Time

	// Asynchronous content AI batch progress (per job id)
	aiJobsMu sync.Mutex
	aiJobs   map[string]*contentAIJobProgress
}

// New builds the server and its router.
func New(cfg *config.Config, d *db.DB, st *store.Store, themes *theme.Set, plugins *plugin.Manager, adminFS, brandFS, themeFS fs.FS, logger *slog.Logger, version string) *Server {
	s := &Server{
		Cfg: cfg, DB: d, Store: st, Themes: themes, Plugins: plugins,
		AdminFS: adminFS, BrandFS: brandFS, ThemeFS: themeFS,
		Logger: logger, Version: version, StartedAt: time.Now(),
		limiter:   newKeyLimiter(),
		stats:     newStatsRecorder(st),
		captcha:   newCaptchaStore(),
		pageCache: newPageCache(),
		aiLimiter: newAIRateLimiter(20, time.Hour),
	}
	s.smokeToken = ensureSmokeToken(cfg.DataDir)
	if st != nil {
		_ = st.SetDataDir(cfg.DataDir)
	}
	s.applyIntegrationEnv(context.Background())
	s.Render = &render.Renderer{
		Themes:      themes,
		Settings:    st.Settings,
		MediaURL:    st.MediaURL,
		Version:     version,
		SiteBaseURL: cfg.BaseURL,
	}
	if plugins != nil {
		s.Render.Slots = plugins.SlotHTML
	}
	s.handler = s.gzipMiddleware(s.pageCacheMiddleware(s.routes()))
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) routes() http.Handler {
	r := chi.NewRouter()
	s.router = r
	r.Use(RequestID)
	r.Use(s.AccessLog)
	r.Use(s.Recoverer)
	r.Use(s.SecurityHeaders)
	r.Use(s.IPFilter)
	r.Use(s.LoadSession)
	r.Use(s.wafMiddleware)
	r.Use(s.installGate)
	r.Use(s.canonicalRedirect)
	r.Use(s.maintenanceGate)
	r.Use(s.permalinkModeMiddleware)

	// public assets & feeds
	r.Get("/favicon.ico", s.handleFavicon)
	r.Get("/manifest.webmanifest", s.handleManifest)
	r.Get("/sw.js", s.handleSW)
	r.Get("/offline", s.handleOffline)
	r.Get("/robots.txt", s.handleRobots)
	r.Get("/feed.xml", s.handleFeed)
	r.Get("/og/{slug}.png", s.handleOG)
	r.Get("/sitemap.xml", s.handleSitemap)
	r.Get("/sitemap-posts.xml", s.handleSitemapSegment("posts"))
	r.Get("/sitemap-pages.xml", s.handleSitemapSegment("pages"))
	r.Get("/sitemap-taxonomy.xml", s.handleSitemapSegment("taxonomy"))
	r.Handle("/assets/*", http.StripPrefix("/assets/", s.staticFrom(s.BrandFS, "assets")))
	r.Get("/themes/{name}/assets/*", s.handleThemeAsset)
	r.Get("/media/proxy/*", s.handleMediaProxy)
	r.Handle("/media/*", http.StripPrefix("/media/", http.HandlerFunc(s.handleMediaFile)))
	r.Handle("/uploads/*", http.StripPrefix("/uploads/", http.HandlerFunc(s.handleUploadFile)))
	r.Get("/metrics", metrics.Handler)
	r.Get("/healthz", s.handleHealthz)
	r.Get("/api/v1/search/suggest", s.apiSearchSuggest)
	r.Get("/api/v1/version", s.handleVersion)
	r.Post("/csp-report", s.handleCSPReport)
	r.Post("/comment", s.CSRF(http.HandlerFunc(s.handleCommentPost)).ServeHTTP)
	r.Post("/comment/{id}/like", s.handleCommentLike)
	r.Delete("/comment/{id}/like", s.handleCommentUnlike)
	r.Post("/comment/{id}/report", s.CSRF(http.HandlerFunc(s.handleCommentReport)).ServeHTTP)
	r.Post("/comment/subscribe", s.CSRF(http.HandlerFunc(s.handleCommentSubscribe)).ServeHTTP)
	r.Get("/comment/unsubscribe", s.handleCommentUnsubscribe)
	r.Get("/reader/login", s.handleReaderLoginPage)
	r.Get("/reader/register", s.handleReaderRegisterPage)
	r.Get("/reader", s.handleReaderMePage)
	r.Get("/privacy", s.handlePrivacy)
	r.Get("/forms", s.handleFormsIndex)
	r.Get("/forms/{slug}", s.handleFormPage)

	// admin API
	r.Route("/api/v1", func(api chi.Router) {
		api.Get("/install/status", s.apiInstallStatus)
		api.Post("/install", s.apiInstall)
		api.Post("/csp-report", s.handleCSPReport)
		api.Post("/auth/login", s.apiLogin)
		api.Post("/auth/forgot", s.apiForgotPassword)
		api.Get("/themes", s.apiThemeList) // public metadata for login page branding
		api.Get("/comments/captcha", s.apiCommentCaptcha)
		api.Get("/openapi.json", s.apiOpenAPI)
		api.Post("/ops/smoke/report", s.apiSmokeReport)
		s.communityPublicRoutes(api)
		s.submissionsPublicRoutes(api)
		s.publicFeatureRoutes(api)
		s.mailDeliveryPublicRoutes(api)
		s.ssoPublicRoutes(api)
		s.marketCenterPublicRoutes(api)
		s.searchConfigPublicRoutes(api)
		s.samlPublicRoutes(api)
		api.Post("/cron/{task}", s.apiCronRun)
		api.Handle("/scim/v2", s.scimHandler())
		api.Handle("/scim/v2/*", s.scimHandler())

		api.Group(func(priv chi.Router) {
			priv.Use(s.RequireAuth)
			priv.Use(s.CSRF)
			priv.Get("/me", s.apiMe)
			priv.Post("/auth/logout", s.apiLogout)
			priv.Get("/auth/sessions", s.apiSessionList)
			priv.Delete("/auth/sessions/{id}", s.apiSessionRevoke)
			priv.Post("/auth/sessions/revoke-others", s.apiSessionRevokeOthers)
			priv.Get("/notifications", s.apiNotificationList)
			priv.Post("/notifications/{id}/read", s.apiNotificationRead)
			priv.Post("/notifications/read-all", s.apiNotificationReadAll)
			priv.Post("/auth/passkey/register/begin", s.apiPasskeyRegisterBegin)
			priv.Post("/auth/passkey/register/finish", s.apiPasskeyRegisterFinish)
			priv.Get("/auth/passkeys", s.apiPasskeyList)
			priv.Delete("/auth/passkeys/{id}", s.apiPasskeyDelete)
			priv.Get("/dashboard", s.apiDashboard)
			priv.With(s.RequirePerm(auth.PermStatsRead)).Get("/stats/overview", s.apiStatsOverview)
			priv.With(s.RequirePerm(auth.PermStatsRead)).Get("/stats/funnel", s.apiStatsFunnel)
			priv.With(s.RequirePerm(auth.PermStatsRead)).Get("/stats/report", s.apiStatsReport)
			priv.With(s.RequirePerm(auth.PermStatsRead)).Get("/stats/export", s.apiStatsExport)
			priv.With(s.RequirePerm(auth.PermStatsRead)).Get("/stats/search", s.apiSearchStats)
			priv.With(s.RequirePerm(auth.PermContentCreate)).Post("/stats/search/draft", s.apiSearchDraft)
			priv.With(s.RequirePerm(auth.PermStatsRead)).Get("/stats/search/export", s.apiSearchExport)

			priv.Get("/content", s.apiContentList)
			priv.Get("/content/summary", s.apiContentSummary)
			priv.Get("/content/ai-jobs", s.apiContentAIJobsList)
			priv.Post("/content/ai-jobs", s.apiContentAIJobCreate)
			priv.Post("/content/ai-jobs/{id}/cancel", s.apiContentAIJobCancel)
			priv.Post("/content/ai-jobs/{id}/retry", s.apiContentAIJobRetry)
			priv.Post("/content", s.apiContentCreate)
			priv.Get("/content/notes/{id}", s.apiContentNoteByID)
			priv.Delete("/content/notes/{id}", s.apiContentNoteDelete)
			priv.Get("/content/{id}", s.apiContentGet)
			priv.Put("/content/{id}", s.apiContentUpdate)
			priv.Delete("/content/{id}", s.apiContentDelete)
			priv.Post("/content/bulk", s.apiContentBulk)
			priv.Post("/content/ai-batch", s.apiContentAIBatch)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/content/export", s.apiContentExport)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/content/import", s.apiContentImport)
			priv.Post("/content/{id}/publish", s.apiContentPublish)
			priv.Post("/content/{id}/unpublish", s.apiContentUnpublish)
			priv.Post("/content/{id}/restore", s.apiContentRestore)
			priv.Post("/content/{id}/schedule", s.apiContentSchedule)
			priv.Get("/content/{id}/revisions", s.apiRevisionList)
			priv.Get("/content/{id}/revisions/compare", s.apiRevisionCompare)
			priv.Get("/content/{id}/revisions/{rev}", s.apiRevisionGet)
			priv.Get("/content/{id}/revisions/{rev}/diff", s.apiRevisionDiff)
			priv.Post("/content/{id}/revisions/{rev}/restore", s.apiRevisionRestore)
			priv.Post("/content/{id}/translate", s.apiContentTranslate)
			priv.Get("/content/{id}/translations", s.apiContentTranslations)
			priv.Get("/content/{id}/segments", s.apiContentSegments)
			priv.Post("/content/{id}/segments/sync", s.apiContentSegmentsSync)
			priv.Post("/content/{id}/pull-source", s.apiContentPullSource)
			priv.Post("/content/{id}/preview", s.apiContentPreview)
			priv.Post("/content/{id}/preview-link", s.apiContentPreviewLink)
			priv.Get("/content/{id}/notes", s.apiContentNoteList)
			priv.Post("/content/{id}/notes", s.apiContentNoteCreate)
			priv.Get("/content/calendar", s.apiContentCalendar)
			priv.Get("/widgets", s.apiWidgetsGet)
			priv.Post("/content/{id}/approve", s.apiContentApprove)
			priv.Post("/content/review/reject", s.apiReviewBatchReject)
			priv.Get("/review/activity", s.apiReviewActivity)
			priv.Post("/content/{id}/reject", s.apiContentReject)
			priv.Post("/content/{id}/submit-review", s.apiContentSubmit)
			priv.Get("/content/review", s.apiReviewList)
			priv.Post("/content/review/approve", s.apiReviewBatchApprove)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/cdn/purge", s.apiCDNPurge)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/backup/webdav/test", s.apiWebdavTest)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/update/check", s.apiUpdateCheck)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/update/stage", s.apiUpdateStage)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/update/apply", s.apiUpdateApply)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/update/rollback", s.apiUpdateRollback)
			priv.Get("/roles", s.apiRolesGet)
			priv.Put("/roles", s.apiRolesPut)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/roles/reset", s.apiRolesReset)
			priv.Get("/themes/market", s.apiThemeMarket)
			s.communityAdminRoutes(priv)
			s.submissionsAdminRoutes(priv)
			s.meiliRoutes(priv)
			s.compensationRoutes(priv)
			s.observabilityRoutes(priv)
			s.auditComplianceRoutes(priv)
			s.marketCenterRoutes(priv)
			s.searchWizardRoutes(priv)
			s.searchConfigRoutes(priv)
			s.disasterRecoveryRoutes(priv)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/market/center/admin/review", s.apiMarketReviewQueue)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/market/center/entries/{id}/submit", s.apiMarketEntrySubmit)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/market/center/entries/{id}/review", s.apiMarketEntryReview)
			priv.With(s.RequirePerm(auth.PermThemeManage)).Post("/themes/market/{id}", s.apiThemeMarketInstall)
			priv.Get("/themes/market/{id}/backups", s.apiThemeMarketBackups)
			priv.With(s.RequirePerm(auth.PermThemeManage)).Post("/themes/market/{id}/rollback", s.apiThemeMarketRollback)
			priv.Put("/widgets", s.apiWidgetsPut)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/content/import/{format}", s.apiContentImportFile)
			priv.Post("/ai/assist", s.apiAIAssist)
			priv.Get("/ai/prompts", s.apiAIPromptList)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ai/prompts", s.apiAIPromptSave)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Delete("/ai/prompts/{id}", s.apiAIPromptDelete)
			priv.Get("/ai/status", s.apiAIStatus)
			priv.Post("/ai/test", s.apiAITest)
			priv.With(s.RequirePerm(auth.PermStatsRead)).Get("/ai/usage", s.apiAIUsage)
			priv.Post("/content/review/route", s.apiReviewRoute)

			priv.Get("/pages/tree", s.apiPagesTree)
			priv.With(s.RequirePerm(auth.PermContentUpdateAny)).Post("/pages/{id}/move", s.apiPageMove)

			priv.Get("/taxonomy", s.apiTaxonomyList)
			priv.With(s.RequirePerm(auth.PermTaxonomyManage)).Post("/taxonomy", s.apiTaxonomyCreate)
			priv.With(s.RequirePerm(auth.PermTaxonomyManage)).Put("/taxonomy/{id}", s.apiTaxonomyUpdate)
			priv.With(s.RequirePerm(auth.PermTaxonomyManage)).Delete("/taxonomy/{id}", s.apiTaxonomyDelete)

			priv.Get("/media", s.apiMediaList)
			priv.Get("/media/folders", s.apiMediaFolders)
			priv.Post("/media", s.apiMediaUpload)
			priv.Post("/media/batch", s.apiMediaBatch)
			priv.Post("/media/presign", s.apiMediaPresign)
			priv.Post("/media/commit", s.apiMediaCommit)
			priv.Get("/media/{id}", s.apiMediaGet)
			priv.With(s.RequirePerm(auth.PermMediaManage)).Put("/media/{id}", s.apiMediaUpdate)
			priv.With(s.RequirePerm(auth.PermMediaManage)).Post("/media/{id}/replace", s.apiMediaReplace)
			priv.With(s.RequirePerm(auth.PermMediaManage)).Delete("/media/{id}", s.apiMediaDelete)

			priv.Post("/comments/{id}/reply", s.apiCommentReply)
			priv.Put("/comments/{id}/reply", s.apiCommentReplyUpdate)
			priv.Post("/comments/{id}/withdraw", s.apiCommentWithdraw)
			priv.With(s.RequirePerm(auth.PermCommentModerate)).Get("/comments/replies", s.apiCommentReplies)
			priv.With(s.RequirePerm(auth.PermCommentModerate)).Get("/comments", s.apiCommentList)
			priv.With(s.RequirePerm(auth.PermCommentModerate)).Get("/comments/reports", s.apiCommentReports)
			priv.With(s.RequirePerm(auth.PermCommentModerate)).Post("/comments/reports/{id}/resolve", s.apiCommentReportResolve)
			priv.With(s.RequirePerm(auth.PermCommentModerate)).Post("/comments/{id}/status", s.apiCommentStatus)
			priv.With(s.RequirePerm(auth.PermCommentModerate)).Delete("/comments/{id}", s.apiCommentDelete)

			priv.With(s.RequirePerm(auth.PermUserManage)).Get("/users", s.apiUserList)
			priv.With(s.RequirePerm(auth.PermUserManage)).Post("/users", s.apiUserCreate)
			priv.With(s.RequirePerm(auth.PermUserManage)).Put("/users/{id}", s.apiUserUpdate)
			priv.With(s.RequirePerm(auth.PermUserManage)).Delete("/users/{id}", s.apiUserDelete)
			priv.With(s.RequirePerm(auth.PermUserManage)).Put("/users/{id}/password", s.apiUserPassword)
			priv.Put("/profile", s.apiProfileUpdate)
			priv.Put("/profile/password", s.apiProfilePassword)

			priv.Get("/2fa", s.apiTOTPStatus)
			priv.Get("/2fa/status", s.apiTOTPStatus)
			priv.Post("/2fa/setup", s.apiTOTPSetup)
			priv.Post("/2fa/confirm", s.apiTOTPConfirm)
			priv.Post("/2fa/disable", s.apiTOTPDisable)
			priv.Post("/2fa/recovery/regenerate", s.apiTOTPRecoveryRegenerate)

			priv.Get("/tokens", s.apiTokenList)
			priv.Post("/tokens", s.apiTokenCreate)
			priv.Delete("/tokens/{id}", s.apiTokenDelete)

			priv.Get("/webhooks", s.apiWebhookList)
			priv.Post("/webhooks", s.apiWebhookCreate)
			priv.Put("/webhooks/{id}", s.apiWebhookUpdate)
			priv.Delete("/webhooks/{id}", s.apiWebhookDelete)
			priv.Post("/webhooks/{id}/test", s.apiWebhookTest)
			priv.Get("/webhooks/{id}/deliveries", s.apiWebhookDeliveries)

			priv.Get("/pages/templates", s.apiPageTemplates)
			priv.Get("/settings", s.apiSettingsGet)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/mailin/test", s.apiMailinTest)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/mailin/poll", s.apiMailinPoll)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Put("/settings", s.apiSettingsPut)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/settings/mail/test", s.apiMailTest)
			priv.Get("/menus", s.apiMenusGet)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Put("/menus", s.apiMenusPut)
			priv.With(s.RequirePerm(auth.PermThemeManage)).Post("/themes/install", s.apiThemeInstall)
			priv.With(s.RequirePerm(auth.PermThemeManage)).Post("/themes/{id}/activate", s.apiThemeActivate)
			priv.Get("/themes/preview/exit", s.apiThemePreviewExit)
			priv.Get("/themes/{id}/preview", s.apiThemePreview)
			r.Get("/preview/exit", s.handlePreviewExit)
			r.Get("/preview/compare", s.handlePreviewCompare)
			priv.With(s.RequirePerm(auth.PermThemeManage)).Post("/themes/{id}/restore", s.apiThemeRestore)
			priv.With(s.RequirePerm(auth.PermThemeManage)).Get("/themes/{id}/files", s.apiThemeFiles)
			priv.With(s.RequirePerm(auth.PermThemeManage)).Get("/themes/{id}/file", s.apiThemeFileRead)
			priv.With(s.RequirePerm(auth.PermThemeManage)).Put("/themes/{id}/file", s.apiThemeFileWrite)
			priv.With(s.RequirePerm(auth.PermThemeManage)).Post("/themes/{id}/file/restore", s.apiThemeFileRestore)
			priv.With(s.RequirePerm(auth.PermThemeManage)).Post("/themes/{id}/reload", s.apiThemeReload)
			priv.With(s.RequirePerm(auth.PermThemeManage)).Get("/themes/{id}/export", s.apiThemeExport)

			priv.Get("/plugins", s.apiPluginList)
			priv.With(s.RequirePerm(auth.PermPluginInstall)).Post("/plugins/install", s.apiPluginInstall)
			priv.With(s.RequirePerm(auth.PermPluginInstall)).Post("/plugins/upgrade", s.apiPluginUpgrade)
			priv.With(s.RequirePerm(auth.PermPluginManage)).Post("/plugins/{id}/rollback", s.apiPluginRollback)
			priv.With(s.RequirePerm(auth.PermPluginManage)).Post("/plugins/{id}/enable", s.apiPluginEnable)
			priv.With(s.RequirePerm(auth.PermPluginManage)).Post("/plugins/{id}/disable", s.apiPluginDisable)
			priv.With(s.RequirePerm(auth.PermPluginManage)).Delete("/plugins/{id}", s.apiPluginDelete)
			priv.With(s.RequirePerm(auth.PermPluginManage)).Get("/plugins/{id}/logs", s.apiPluginLogs)
			priv.Get("/plugins/catalog", s.apiPluginCatalog)
			priv.Get("/market/ratings", s.apiMarketRatings)
			priv.Post("/market/ratings", s.apiMarketRate)
			priv.Delete("/market/ratings", s.apiMarketRatingDelete)
			priv.Get("/market/ratings/people", s.apiMarketRatingPeople)
			priv.Get("/plugins/updates", s.apiPluginUpdates)
			priv.Get("/plugins/autoupdate/check", s.apiPluginAutoUpdateCheck)
			priv.Get("/plugins/updates/export.csv", s.apiPluginUpdatesCSV)
			priv.Post("/plugins/autoupdate/run", s.apiPluginAutoUpdateRun)
			priv.Get("/plugins/autoupdate/progress", s.apiPluginAutoUpdateProgress)
			priv.Get("/plugins/autoupdate/stream", s.apiPluginAutoUpdateStream)
			priv.With(s.RequirePerm(auth.PermPluginInstall)).Post("/plugins/catalog/{id}/install", s.apiPluginCatalogInstall)
			priv.With(s.RequirePerm(auth.PermPluginInstall)).Post("/plugins/catalog/{id}/upgrade", s.apiPluginCatalogUpgrade)
			priv.With(s.RequirePerm(auth.PermPluginManage)).Get("/plugins/sources", s.apiPluginSourcesGet)
			priv.With(s.RequirePerm(auth.PermPluginManage)).Put("/plugins/sources", s.apiPluginSourcesPut)

			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/storage/guide", s.apiStorageGuide)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/health", s.apiOpsHealth)
			priv.With(s.RequirePerm(auth.PermAuditRead)).Get("/ops/audit", s.apiAuditList)
			priv.With(s.RequirePerm(auth.PermAuditRead)).Get("/ops/audit/export", s.apiAuditExport)
			priv.With(s.RequirePerm(auth.PermAuditRead)).Get("/ops/audit/verify", s.apiAuditVerify)
			priv.With(s.RequirePerm(auth.PermAuditRead)).Get("/ops/audit/anchor", s.apiAuditAnchorGet)
			priv.With(s.RequirePerm(auth.PermAuditRead)).Post("/ops/audit/anchor", s.apiAuditAnchorPost)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/jobs", s.apiJobsList)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/jobs", s.apiJobCreate)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/jobs/{id}/retry", s.apiJobRetry)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/jobs/{id}/run", s.apiJobRun)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Delete("/ops/jobs/{id}", s.apiJobDelete)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/backup", s.apiBackupCreate)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/backups", s.apiBackupList)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/notify/test", s.apiNotifyTest)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/backups/preview", s.apiBackupPreview)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/backups/drill", s.apiBackupDrill)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/backups/remote", s.apiBackupRemoteList)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/backups/remote/fetch", s.apiBackupRemoteFetch)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/backups/remote/incremental", s.apiBackupRemoteIncremental)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/backups/remote/manifests", s.apiBackupRemoteManifests)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/backups/remote/manifest/fetch", s.apiBackupRemoteManifestFetch)
			priv.With(s.RequirePerm(auth.PermSystemSuper)).Post("/ops/scan-links", s.apiScanLinks)
			priv.With(s.RequirePerm(auth.PermSystemSuper)).Get("/ops/link-report", s.apiLinkReport)
			priv.With(s.RequirePerm(auth.PermSystemSuper)).Delete("/ops/link-report", s.apiClearLinkReport)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/restore", s.apiBackupRestore)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/restore-points", s.apiRestorePointList)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/restore-points", s.apiRestorePointCreate)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Delete("/ops/restore-points/{name}", s.apiRestorePointDelete)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/restore-points/cleanup", s.apiRestorePointCleanup)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/restore/status", s.apiRestoreStatus)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/restore/rollback", s.apiRestoreRollback)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/pitr", s.apiPITRList)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/pitr/run", s.apiPITRRun)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/pitr/journal", s.apiPITRJournalStats)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/pitr/journal/preview", s.apiPITRJournalPreview)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/pitr/journal/restore", s.apiPITRJournalRestore)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/pitr/journal/run", s.apiPITRJournalRun)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/site-incremental", s.apiSiteIncList)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/site-incremental/run", s.apiSiteIncRun)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/site-incremental/restore", s.apiSiteIncRestore)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/drill-runs", s.apiDrillRuns)
			priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/drill/run", s.apiDrillRunNow)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/kms/status", s.apiKMSStatus)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/kms/enable", s.apiKMSEnable)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/kms/disable", s.apiKMSDisable)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/redis/status", s.apiRedisStatus)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/redis/test", s.apiRedisTest)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/settings/rotate-key", s.apiSettingsRotateKey)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/logs", s.apiLogs)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/db", s.apiDBInfo)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/optimize", s.apiOptimize)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/cache/clear", s.apiCacheClear)

			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/export", s.apiExport)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/export/wxr", s.apiExportWXR)
			priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/import", s.apiImport)
		})
	})

	// admin SPA (history fallback)
	r.Handle("/admin", s.spa())
	r.Handle("/admin/*", s.spa())

	// install wizard (Go rendered, works without the SPA)
	r.Get("/install", s.handleInstallPage)
	r.Post("/install", s.CSRF(http.HandlerFunc(s.handleInstallSubmit)).ServeHTTP)
	r.Get("/reset", s.installGate(http.HandlerFunc(s.handleResetPage)).ServeHTTP)
	r.Post("/reset", s.installGate(s.CSRF(http.HandlerFunc(s.handleResetPage))).ServeHTTP)

	// public site
	r.Get("/search", s.handleSearch)
	r.Get("/archives", s.handleArchives)
	r.Get("/categories", s.handleCategories)
	r.Get("/categories/{slug}", s.handleCategory)
	r.Get("/tags", s.handleTags)
	r.Get("/tags/{slug}", s.handleTag)
	r.Get("/authors/{id}", s.handleAuthor)
	r.Get("/posts/{slug}", s.handlePost)
	r.Get("/en/posts/{slug}", s.handlePostEn)
	r.Get("/", s.handleIndex)
	r.Get("/{slug}", s.handlePage)

	r.NotFound(s.handleNotFound)
	return r
}

// staticFrom serves files from an fs.FS sub-tree with long cache headers.
func (s *Server) staticFrom(fsys fs.FS, prefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fsys == nil {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" || strings.Contains(name, "..") {
			http.NotFound(w, r)
			return
		}
		clean := strings.TrimPrefix(name, prefix+"/")
		data, err := fs.ReadFile(fsys, clean)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		http.ServeContent(w, r, path.Base(clean), time.Time{}, bytes.NewReader(data))
	})
}

func (s *Server) handleThemeAsset(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	rel := strings.TrimPrefix(chi.URLParam(r, "*"), "/")
	if strings.Contains(rel, "..") || name == "" {
		http.NotFound(w, r)
		return
	}
	t := s.Themes.Get(name)
	if t == nil || t.FS == nil {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(t.FS, path.Join("assets", rel))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeContent(w, r, path.Base(rel), time.Time{}, bytes.NewReader(data))
}

// spa serves the admin single page app with history fallback.
func (s *Server) spa() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.AdminFS == nil {
			http.Error(w, "admin bundle missing", http.StatusNotFound)
			return
		}
		rel := strings.TrimPrefix(r.URL.Path, "/admin")
		rel = strings.TrimPrefix(rel, "/")
		if rel != "" && !strings.Contains(rel, "..") {
			if data, err := fs.ReadFile(s.AdminFS, "admin/dist/"+rel); err == nil {
				if strings.HasPrefix(rel, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.ServeContent(w, r, path.Base(rel), time.Time{}, bytes.NewReader(data))
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		index, err := fs.ReadFile(s.AdminFS, "admin/dist/index.html")
		if err != nil {
			http.Error(w, "admin bundle missing", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if nonce := nonceFrom(r); nonce != "" {
			index = bytes.Replace(index, []byte("<script>"), []byte(`<script nonce="`+nonce+`">`), 1)
		}
		_, _ = w.Write(index)
	})
}

// StartWorkers launches the background scheduler (publish, cleanup, purge).
func (s *Server) StartWorkers(ctx context.Context) {
	if err := s.installPITRJournal(ctx); err != nil && s.Logger != nil {
		s.Logger.Warn("install pitr journal triggers", "err", err)
	}
	s.prunePITRJournal(ctx)
	go s.runLeaderElection(ctx)
	go s.runRedisInvalidation(ctx)
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runWithLock(ctx, "worker:mail", 2*time.Minute, s.processMailQueue)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		s.runScheduled(ctx)
		s.runScheduledDrillCheck(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runWithLock(ctx, "worker:scheduled", 5*time.Minute, func(c context.Context) {
					s.runScheduled(c)
					s.runScheduledDrillCheck(c)
				})
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		s.runJobs(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runWithLock(ctx, "worker:jobs", 3*time.Minute, s.runJobs)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runWithLock(ctx, "worker:webhook", 2*time.Minute, s.runWebhookRetries)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		s.runWithLock(ctx, "worker:readers", 5*time.Minute, func(c context.Context) {
			if n, err := s.Store.ExpireReaders(c); err == nil && n > 0 {
				s.Logger.Info("readers expired", "count", n)
			}
			s.runReaderPlanReminders(c)
			s.prunePITRJournal(c)
		})
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runWithLock(ctx, "worker:readers", 5*time.Minute, func(c context.Context) {
					if n, err := s.Store.ExpireReaders(c); err == nil && n > 0 {
						s.Logger.Info("readers expired", "count", n)
					}
					s.prunePITRJournal(c)
					s.runReaderPlanReminders(c)
				})
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runWithLock(ctx, "worker:reviewsla", 5*time.Minute, s.runReviewSLA)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runPITRSecondCheck(ctx)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(pitrWALPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runPITRWALCheck(ctx)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runPITRWALMirror(ctx)
			}
		}
	}()

	go func() {
		ticker := time.NewTicker(3 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runWithLock(ctx, "worker:mailin", 5*time.Minute, func(c context.Context) {
					runCtx, cancel := context.WithTimeout(c, 90*time.Second)
					defer cancel()
					s.pollMailin(runCtx)
					s.pollBounces(runCtx)
				})
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		s.runScheduledBackup(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runWithLock(ctx, "worker:backup", 10*time.Minute, s.runScheduledBackup)
			}
		}
	}()
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(90 * time.Second):
		}
		s.runWithLock(ctx, "worker:pluginupdate", 10*time.Minute, func(c context.Context) { s.runPluginAutoUpdate(c) })
		for {
			timer := time.NewTimer(s.autoUpdateInterval(ctx))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				s.runWithLock(ctx, "worker:pluginupdate", 10*time.Minute, func(c context.Context) { s.runPluginAutoUpdate(c) })
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Minute):
		}
		s.runWithLock(ctx, "worker:themeupdate", 10*time.Minute, s.runThemeAutoUpdate)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runWithLock(ctx, "worker:themeupdate", 10*time.Minute, s.runThemeAutoUpdate)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runWithLock(ctx, "worker:restorepoints", 5*time.Minute, s.runRestorePointsWorker)
				s.runWithLock(ctx, "worker:cache", 5*time.Minute, s.cleanupSharedCache)
				s.runWithLock(ctx, "worker:pitr", 10*time.Minute, s.runPITRCheck)
				s.runWithLock(ctx, "worker:incsite", 15*time.Minute, s.runSiteIncrementalCheck)
				s.runWithLock(ctx, "worker:compensation", 10*time.Minute, s.runCompensation)
				s.runWithLock(ctx, "worker:observability", 5*time.Minute, s.runObservability)
				s.runWithLock(ctx, "worker:dr", 10*time.Minute, s.runDRCheck)
			}
		}
	}()
}

func (s *Server) runScheduled(ctx context.Context) {
	s.checkAlerts(ctx)
	if n, err := s.Store.PublishDue(ctx); err != nil {
		s.Logger.Warn("publish scheduled failed", "err", err)
	} else if n > 0 {
		s.Logger.Info("published scheduled content", "count", n)
		go func() {
			mctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if _, err := s.meiliReindexAll(mctx); err != nil && s.Logger != nil {
				s.Logger.Warn("meili reindex after scheduled publish failed", "err", err)
			}
		}()
	}
	if n, err := s.Store.CleanupSessions(ctx); err != nil {
		s.Logger.Warn("session cleanup failed", "err", err)
	} else if n > 0 {
		s.Logger.Debug("cleaned sessions", "count", n)
	}
	retention := 30
	if v := s.Store.Settings(ctx)["site.trash_retention_days"]; v != "" {
		if parsed, err := strconv.Atoi(v); err == nil {
			retention = parsed
		}
	}
	if retention > 0 {
		if n, err := s.Store.TrashOlderThan(ctx, time.Duration(retention)*24*time.Hour); err != nil {
			s.Logger.Warn("trash purge failed", "err", err)
		} else if n > 0 {
			s.Logger.Info("purged trash", "count", n, "days", retention)
		}
	}
	if n, err := s.Store.PruneNotifications(ctx); err != nil {
		s.Logger.Warn("notification prune failed", "err", err)
	} else if n > 0 {
		s.Logger.Debug("pruned notifications", "count", n)
	}
	if s.Plugins != nil {
		s.Plugins.GC(ctx)
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.PingContext(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded", "db": "error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"db":      "ok",
		"version": s.Version,
		"go":      runtime.Version(),
		"uptime":  int64(time.Since(s.StartedAt).Seconds()),
		"ffmpeg":  media.FFmpegAvailable(),
	})
}

func (s *Server) notInstalled() bool {
	return !s.Store.Installed(context.Background())
}

func (s *Server) siteURL(r *http.Request) string {
	if s.Cfg.BaseURL != "" {
		return strings.TrimRight(s.Cfg.BaseURL, "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
		scheme = proto
	}
	return fmt.Sprintf("%s://%s", scheme, r.Host)
}
