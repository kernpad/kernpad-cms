package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/av"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

// submissionsPublicRoutes registers reader-facing submission and privacy endpoints.
func (s *Server) submissionsPublicRoutes(api chi.Router) {
	api.Post("/reader/submissions", s.apiReaderSubmissionCreate)
	api.Get("/reader/submissions", s.apiReaderSubmissionList)
	api.Get("/reader/export", s.apiReaderExport)
	api.Post("/reader/delete", s.apiReaderDelete)
}

// submissionsAdminRoutes registers admin endpoints for submissions, roles and duplicate checks.
func (s *Server) submissionsAdminRoutes(priv chi.Router) {
	priv.Post("/roles", s.apiRoleUpsert)
	priv.Delete("/roles/{id}", s.apiRoleDelete)
	priv.Post("/content/duplicates", s.apiContentDuplicates)
	priv.With(s.RequirePerm(auth.PermContentApprove)).Get("/submissions", s.apiSubmissionList)
	priv.With(s.RequirePerm(auth.PermContentApprove)).Post("/submissions/{id}/approve", s.apiSubmissionApprove)
	priv.With(s.RequirePerm(auth.PermContentApprove)).Post("/submissions/{id}/reject", s.apiSubmissionReject)
}

// ---- duplicate check ----

func (s *Server) apiContentDuplicates(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID         string `json:"id"`
		Title      string `json:"title"`
		ContentRaw string `json:"content_raw"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	matches, err := s.Store.SimilarContents(r.Context(), req.ID, req.Title, req.ContentRaw, 5)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": matches})
}

// ---- reader submissions ----

func (s *Server) submissionsEnabled(ctx context.Context) bool {
	st := s.Store.Settings(ctx)
	return st["readers.enabled"] != "0" && st["readers.submissions"] != "0"
}

func (s *Server) apiReaderSubmissionCreate(w http.ResponseWriter, r *http.Request) {
	rd := s.readerFrom(r)
	if rd == nil {
		writeError(w, http.StatusUnauthorized, "login_required", "请先登录读者账号")
		return
	}
	if !s.submissionsEnabled(r.Context()) {
		writeError(w, http.StatusForbidden, "submissions_disabled", "站点暂未开放读者投稿")
		return
	}
	var req struct {
		Title      string `json:"title"`
		ContentRaw string `json:"content_raw"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	title := strings.TrimSpace(req.Title)
	raw := strings.TrimSpace(req.ContentRaw)
	if title == "" {
		writeError(w, http.StatusBadRequest, "title_required", "标题不能为空")
		return
	}
	if len([]rune(title)) > 200 {
		writeError(w, http.StatusBadRequest, "title_too_long", "标题不能超过 200 字")
		return
	}
	if raw == "" {
		writeError(w, http.StatusBadRequest, "content_required", "正文不能为空")
		return
	}
	if len(raw) > 200000 {
		writeError(w, http.StatusBadRequest, "content_too_long", "正文过长（上限约 20 万字符）")
		return
	}
	if n, err := s.Store.CountPendingSubmissions(r.Context(), rd.ID); err == nil && n >= 10 {
		writeError(w, http.StatusTooManyRequests, "too_many_pending", "待审核投稿已达 10 篇，请等待审核后再提交")
		return
	}
	sub := &store.Submission{Title: title, ContentRaw: req.ContentRaw}
	if rd.Name != "" {
		sub.ReaderName = rd.Name
	} else {
		sub.ReaderName = rd.Email
	}
	sub.ReaderID = rd.ID
	sub.ReaderEmail = rd.Email
	if err := s.Store.CreateSubmission(r.Context(), sub); err != nil {
		storeErr(w, err)
		return
	}
	s.Store.NotifyRoles(r.Context(), []string{model.RoleSuperAdmin, model.RoleAdmin, model.RoleEditor},
		"submission", "新的读者投稿", title+" · "+sub.ReaderName, "/admin/community?tab=submissions")
	s.audit(r, "submission.create", "submission", sub.ID, "读者投稿："+title)
	writeJSON(w, http.StatusCreated, map[string]any{"submission": sub})
}

func (s *Server) apiReaderSubmissionList(w http.ResponseWriter, r *http.Request) {
	rd := s.readerFrom(r)
	if rd == nil {
		writeError(w, http.StatusUnauthorized, "login_required", "请先登录读者账号")
		return
	}
	items, err := s.Store.SubmissionsByReader(r.Context(), rd.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) apiSubmissionList(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	page, size := pageParams(r, 30)
	items, total, err := s.Store.ListSubmissions(r.Context(), status, size, (page-1)*size)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "limit": size, "offset": (page - 1) * size})
}

func (s *Server) apiSubmissionApprove(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || (!auth.Can(u.Role, auth.PermContentApprove) && !auth.Can(u.Role, auth.PermContentPublish)) {
		writeError(w, http.StatusForbidden, "forbidden", "没有发布权限")
		return
	}
	sub, err := s.Store.SubmissionByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if sub.Status != "pending" {
		writeError(w, http.StatusConflict, "already_reviewed", "该投稿已处理")
		return
	}
	c := &model.Content{
		Type: "post", Title: sub.Title, Slug: slugifyName(sub.Title),
		ContentRaw: sub.ContentRaw, Status: model.ContentDraft, AuthorID: u.ID,
	}
	if c.Slug == "" {
		c.Slug = "submission-" + strings.ToLower(sub.ID)
	}
	s.fillContentDerived(r.Context(), c)
	if err := s.Store.CreateContent(r.Context(), c); err != nil {
		storeErr(w, err)
		return
	}
	if err := s.Store.SetContentStatus(r.Context(), c.ID, model.ContentPublished); err != nil {
		storeErr(w, err)
		return
	}
	if saved, err := s.Store.ContentByID(r.Context(), c.ID); err == nil {
		c = saved
	}
	if err := s.Store.ReviewSubmission(r.Context(), sub.ID, "approved", "", u.ID, c.ID); err != nil {
		storeErr(w, err)
		return
	}
	s.notifyPublished(r.Context(), c)
	s.meiliSyncAsync(c)
	if s.Plugins != nil {
		s.Plugins.AfterSave(r.Context(), c, true)
		s.Plugins.AfterPublish(r.Context(), c)
	}
	s.audit(r, "submission.approve", "submission", sub.ID, "通过读者投稿："+sub.Title+" → 内容 "+c.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "content_id": c.ID, "content": c})
}

func (s *Server) apiSubmissionReject(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	sub, err := s.Store.SubmissionByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if sub.Status != "pending" {
		writeError(w, http.StatusConflict, "already_reviewed", "该投稿已处理")
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	note := strings.TrimSpace(req.Note)
	if len([]rune(note)) > 300 {
		note = string([]rune(note)[:300])
	}
	if err := s.Store.ReviewSubmission(r.Context(), sub.ID, "rejected", note, u.ID, ""); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "submission.reject", "submission", sub.ID, "驳回读者投稿："+sub.Title)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- reader privacy ----

func (s *Server) apiReaderExport(w http.ResponseWriter, r *http.Request) {
	rd := s.readerFrom(r)
	if rd == nil {
		writeError(w, http.StatusUnauthorized, "login_required", "请先登录读者账号")
		return
	}
	exp, err := s.Store.ExportReaderData(r.Context(), rd)
	if err != nil {
		storeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="kernpad-reader-data.json"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	b, _ := json.MarshalIndent(exp, "", "  ")
	_, _ = w.Write(b)
	s.audit(r, "reader.export", "reader", rd.ID, "导出读者个人数据")
}

func (s *Server) apiReaderDelete(w http.ResponseWriter, r *http.Request) {
	rd := s.readerFrom(r)
	if rd == nil {
		writeError(w, http.StatusUnauthorized, "login_required", "请先登录读者账号")
		return
	}
	var req struct {
		Confirm string `json:"confirm"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Confirm != "DELETE" {
		writeError(w, http.StatusBadRequest, "confirm_required", "请输入 DELETE 确认注销")
		return
	}
	n, err := s.Store.DeleteReaderAccount(r.Context(), rd)
	if err != nil {
		storeErr(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: ReaderCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	s.audit(r, "reader.delete", "reader", rd.ID, fmt.Sprintf("读者注销账号，匿名化评论 %d 条", n))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "anonymized_comments": n})
}

// handlePrivacy serves the privacy policy page (/privacy) using the active theme.
func (s *Server) handlePrivacy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := s.Store.Settings(ctx)
	policy := strings.TrimSpace(st["privacy.policy_markdown"])
	if policy == "" {
		policy = defaultPrivacyPolicy(st["privacy.contact_email"])
	}
	now := time.Now().UTC()
	c := &model.Content{
		Type: "page", Slug: "privacy", Title: "隐私政策",
		ContentRaw: policy, ContentHTML: s.renderBody(ctx, policy, "隐私政策", "privacy"),
		Excerpt: "本页说明本站收集哪些信息、如何使用以及如何导出或删除你的数据。",
		Status:  model.ContentPublished, CreatedAt: now, UpdatedAt: now, PublishedAt: &now,
	}
	p := s.newFrontPage(ctx, r)
	p.Type = "page"
	p.Post = c
	p.Current = c
	p.Title = "隐私政策 · " + p.Site.Title
	p.Description = c.Excerpt
	p.Canonical = s.siteBase(r) + "/privacy"
	p.Robots = "index,follow"
	s.renderFront(w, r, "page.html", p)
}

func defaultPrivacyPolicy(contact string) string {
	if strings.TrimSpace(contact) == "" {
		contact = "站点管理员（请通过页脚联系方式联系）"
	}
	return "## 我们收集哪些信息\n\n" +
		"- 读者账号：邮箱地址、显示名称（可选）、密码的不可逆哈希；\n" +
		"- 评论：昵称、邮箱、评论正文、IP 与浏览器标识（仅用于审核与防滥用）；\n" +
		"- 投稿：投稿标题与正文；\n" +
		"- 必要 Cookie：`kp_session`（后台登录）、`kp_csrf`（表单防伪造）、`kp_reader`（读者登录）、`kp_preview_theme`（主题预览，仅管理员）；\n" +
		"- 访问统计：按天聚合的匿名浏览量、访客标识哈希、来源域名与搜索词。\n\n" +
		"## 我们如何使用信息\n\n" +
		"这些信息仅用于提供登录、评论审核、投稿审核、访问统计和站点安全，不用于广告画像，也不出售给第三方。\n\n" +
		"## 你的权利\n\n" +
		"登录读者账号后，可在 [/reader](/reader) 页面**导出我的数据**（JSON）或**注销账号**。注销会删除账号及其会话、订阅与投稿记录，并将历史评论匿名化（保留正文，昵称改为「已注销读者」、清空邮箱）。\n\n" +
		"## Cookie 与本地存储\n\n" +
		"本站仅使用维持登录与偏好所必需的 Cookie 和浏览器本地存储；接受提示后不会再重复显示。\n\n" +
		"## 联系我们\n\n" +
		"如需行使上述权利或对本政策有疑问，请联系：" + contact + "\n"
}

// scanBytes runs the configured ClamAV scan on upload bytes. An empty
// security.clamav_addr disables scanning.
func (s *Server) scanBytes(ctx context.Context, data []byte) (bool, string, error) {
	st := s.Store.Settings(ctx)
	addr := strings.TrimSpace(st["security.clamav_addr"])
	if addr == "" {
		return false, "", nil
	}
	timeout := 10 * time.Second
	if v := strings.TrimSpace(st["security.clamav_timeout_seconds"]); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 120 {
			timeout = time.Duration(n) * time.Second
		}
	}
	return av.Scan(addr, data, timeout)
}

// requireScanResult is used by media upload/replace handlers.
func (s *Server) rejectIfUnsafe(w http.ResponseWriter, r *http.Request, data []byte) bool {
	infected, sig, err := s.scanBytes(r.Context(), data)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "scan_unavailable", "病毒扫描服务不可用，请检查 security.clamav_addr 配置")
		s.audit(r, "media.scan_error", "media", "", "病毒扫描失败："+err.Error())
		return true
	}
	if infected {
		writeError(w, http.StatusUnprocessableEntity, "file_infected", "文件未通过病毒扫描："+sig)
		s.audit(r, "media.infected", "media", "", "上传文件被病毒扫描拦截："+sig)
		return true
	}
	return false
}
