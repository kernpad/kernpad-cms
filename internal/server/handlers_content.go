package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/markdown"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

type contentReq struct {
	Type           string          `json:"type"`
	Title          string          `json:"title"`
	Slug           string          `json:"slug"`
	ContentRaw     string          `json:"content_raw"`
	Excerpt        string          `json:"excerpt"`
	CategoryIDs    []string        `json:"category_ids"`
	TagIDs         []string        `json:"tag_ids"`
	CoverMediaID   string          `json:"cover_media_id"`
	SEOTitle       string          `json:"seo_title"`
	SEODescription string          `json:"seo_description"`
	CanonicalURL   string          `json:"canonical_url"`
	Status         string          `json:"status"`
	ScheduledAt    string          `json:"scheduled_at"`
	Template       string          `json:"template"`
	ParentID       string          `json:"parent_id"`
	SortOrder      int             `json:"sort_order"`
	Version        int             `json:"version"`
	Pinned         bool            `json:"pinned"`
	Featured       bool            `json:"featured"`
	Access         string          `json:"access"`
	Lang           string          `json:"lang"`
	CustomType     string          `json:"custom_type"`
	CustomFields   json.RawMessage `json:"custom_fields"`
}

func (s *Server) loadTaxonomiesByIDs(ctx context.Context, ids []string, kind string) []model.Taxonomy {
	out := make([]model.Taxonomy, 0, len(ids))
	for _, id := range ids {
		t, err := s.Store.TaxonomyByID(ctx, id)
		if err == nil && t.Kind == kind {
			out = append(out, *t)
		}
	}
	return out
}

func (s *Server) fillContentDerived(ctx context.Context, c *model.Content) {
	if c.Excerpt == "" {
		c.Excerpt = markdown.Excerpt(c.ContentRaw, 160)
	}
	c.ContentHTML = s.renderBody(ctx, c.ContentRaw, c.Title, c.Slug)
	if c.CoverMediaID != "" {
		c.CoverURL = s.Store.MediaURL(ctx, c.CoverMediaID)
	}
}

func (s *Server) attachReview(ctx context.Context, items []*model.Content) {
	ids := make([]string, 0, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
	}
	pending := s.Store.PendingReviewIDs(ctx, ids)
	for i := range items {
		if pending[items[i].ID] {
			items[i].ReviewState = StatusPendingReview
		}
	}
}

func (s *Server) apiContentList(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	page, size := pageParams(r, 20)
	f := store.ContentFilter{
		Type:         qStr(r, "type"),
		Status:       qStr(r, "status"),
		Query:        qStr(r, "q"),
		Page:         page,
		Size:         size,
		Sort:         qStr(r, "sort"),
		IncludeTrash: qBool(r, "trash"),
	}
	if f.IncludeTrash {
		// trash=1 表示查看回收站，而不是把回收站混进普通列表。
		f.Status = model.ContentTrash
		f.IncludeTrash = true
	}
	if f.Status == model.ContentTrash {
		f.IncludeTrash = true
	}
	if tid := qStr(r, "taxonomy"); tid != "" {
		f.TaxonomyID = tid
	}
	if !canViewDrafts(u) {
		if f.Status == model.ContentTrash {
			writeJSON(w, http.StatusOK, map[string]any{"items": []*model.Content{}, "total": 0, "page": page, "page_size": size})
			return
		}
		f.Status = model.ContentPublished
	} else if !auth.Can(u.Role, auth.PermContentUpdateAny) {
		f.AuthorID = u.ID
	}
	items, total, err := s.Store.ListContent(r.Context(), f)
	if err != nil {
		storeErr(w, err)
		return
	}
	for _, c := range items {
		if c.CoverMediaID != "" {
			c.CoverURL = s.Store.MediaURL(r.Context(), c.CoverMediaID)
		}
	}
	s.attachReview(r.Context(), items)
	if f.Status == model.ContentTrash {
		days := 30
		if v := strings.TrimSpace(s.Store.Settings(r.Context())["site.trash_retention_days"]); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				days = n
			}
		}
		for _, c := range items {
			if c.DeletedAt != nil {
				exp := c.DeletedAt.Add(time.Duration(days) * 24 * time.Hour)
				c.TrashExpiresAt = &exp
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "page_size": size})
}

// apiContentSummary 返回内容中心各 Tab 的数量，按当前用户权限与可见范围统计。
func (s *Server) apiContentSummary(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	ctx := r.Context()
	count := func(typ, status string) (int, error) {
		f := store.ContentFilter{Type: typ, Status: status, Page: 1, Size: 1}
		if status == model.ContentTrash {
			f.IncludeTrash = true
		}
		if !canViewDrafts(u) {
			f.Status = model.ContentPublished
		} else if !auth.Can(u.Role, auth.PermContentUpdateAny) {
			f.AuthorID = u.ID
		}
		_, total, err := s.Store.ListContent(ctx, f)
		return total, err
	}
	posts, err := count("post", "")
	if err != nil {
		storeErr(w, err)
		return
	}
	pages, err := count("page", "")
	if err != nil {
		storeErr(w, err)
		return
	}
	trash := 0
	if canViewDrafts(u) {
		if trash, err = count("", model.ContentTrash); err != nil {
			storeErr(w, err)
			return
		}
	}
	out := map[string]int{"posts": posts, "pages": pages, "trash": trash}
	if auth.Can(u.Role, auth.PermMediaManage) {
		if n, err := s.Store.CountMedia(ctx); err == nil {
			out["media"] = n
		}
	}
	if auth.Can(u.Role, auth.PermTaxonomyManage) {
		for _, kind := range []string{"category", "tag", "series"} {
			items, _ := s.Store.ListTaxonomy(ctx, kind, false)
			out[kind] = len(items)
		}
		out["taxonomy"] = out["category"] + out["tag"] + out["series"]
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) apiContentCreate(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if !auth.Can(u.Role, auth.PermContentCreate) {
		writeError(w, http.StatusForbidden, "forbidden", "没有创建内容的权限")
		return
	}
	var req contentReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.Type != "post" && req.Type != "page" {
		req.Type = "post"
	}
	if strings.TrimSpace(req.Title) == "" {
		writeError(w, http.StatusBadRequest, "title_required", "标题不能为空")
		return
	}
	pendingReview := s.wantReview(r.Context(), u, req.Status)
	status := model.ContentDraft
	if req.Status != "" && auth.Can(u.Role, auth.PermContentPublish) {
		status = req.Status
	}
	if status != model.ContentDraft && status != model.ContentPublished && status != model.ContentScheduled && status != model.ContentArchived {
		status = model.ContentDraft
	}
	c := &model.Content{
		Type: req.Type, Title: strings.TrimSpace(req.Title), Slug: strings.TrimSpace(req.Slug),
		ContentRaw: req.ContentRaw, Excerpt: req.Excerpt, Status: status,
		AuthorID: u.ID, Template: req.Template, ParentID: req.ParentID, SortOrder: req.SortOrder,
		Pinned: req.Pinned, Featured: req.Featured,
		Access: normalizeAccess(req.Access), Lang: strings.TrimSpace(req.Lang),
		CustomType: strings.TrimSpace(req.CustomType), CustomFields: req.CustomFields,
		CoverMediaID: req.CoverMediaID, SEOTitle: req.SEOTitle, SEODescription: req.SEODescription,
		CanonicalURL: req.CanonicalURL,
		Categories:   s.loadTaxonomiesByIDs(r.Context(), req.CategoryIDs, "category"),
		Tags:         s.loadTaxonomiesByIDs(r.Context(), req.TagIDs, "tag"),
	}
	if c.Slug == "" {
		c.Slug = slugifyName(c.Title)
	}
	if c.Lang == "" {
		c.Lang = "zh-CN"
	}
	if status == model.ContentScheduled {
		t, err := parseAPITime(req.ScheduledAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_schedule", "定时发布时间格式不正确")
			return
		}
		c.ScheduledAt = &t
	}
	s.fillContentDerived(r.Context(), c)
	if c.Type == "page" && req.Template != "" && !s.validPageTemplate(req.Template) {
		writeError(w, http.StatusBadRequest, "bad_template", "未知的页面模板")
		return
	}
	if req.Type == "page" && c.Template == "" {
		c.Template = "page.html"
	}
	if err := s.Store.CreateContent(r.Context(), c); err != nil {
		storeErr(w, err)
		return
	}
	if pendingReview {
		_ = s.beginReview(r.Context(), u, c, "")
		c.ReviewState = StatusPendingReview
	}
	if status == model.ContentPublished {
		_ = s.Store.SetContentStatus(r.Context(), c.ID, model.ContentPublished)
		s.notifyPublished(r.Context(), c)
	}
	if saved, err := s.Store.ContentByID(r.Context(), c.ID); err == nil {
		c = saved
	}
	if pendingReview {
		c.ReviewState = StatusPendingReview
	}
	s.audit(r, "content.create", c.Type, c.ID, "创建《"+c.Title+"》")
	s.meiliSyncAsync(c)
	if s.Plugins != nil {
		s.Plugins.AfterSave(r.Context(), c, true)
	}
	writeJSON(w, http.StatusCreated, c)
}

func parseAPITime(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, strconv.ErrSyntax
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, v, time.Local); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, strconv.ErrSyntax
}

func (s *Server) apiContentGet(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if c.Status != model.ContentPublished && !canViewDrafts(userFrom(r)) {
		writeError(w, http.StatusNotFound, "not_found", "内容不存在")
		return
	}
	if c.CoverMediaID != "" {
		c.CoverURL = s.Store.MediaURL(r.Context(), c.CoverMediaID)
	}
	if s.Store.HasReview(r.Context(), c.ID) {
		c.ReviewState = StatusPendingReview
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) canEdit(r *http.Request, c *model.Content) bool {
	return s.canEditAs(userFrom(r), c)
}

func (s *Server) apiContentUpdate(w http.ResponseWriter, r *http.Request) {
	old, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if !s.canEdit(r, old) {
		writeError(w, http.StatusForbidden, "forbidden", "只能编辑自己的内容")
		return
	}
	if lock, conflict := s.contentLockConflict(r.Context(), r, old.ID); conflict {
		writeLockConflict(w, lock)
		return
	}
	var req contentReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.Version <= 0 {
		writeError(w, http.StatusBadRequest, "version_required", "缺少版本号，请刷新后重试")
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		writeError(w, http.StatusBadRequest, "title_required", "标题不能为空")
		return
	}
	c := *old
	c.Title = strings.TrimSpace(req.Title)
	c.ContentRaw = req.ContentRaw
	c.Excerpt = req.Excerpt
	c.SEOTitle = req.SEOTitle
	c.SEODescription = req.SEODescription
	c.CanonicalURL = req.CanonicalURL
	c.CoverMediaID = req.CoverMediaID
	if c.Type == "page" && req.Template != "" && !s.validPageTemplate(req.Template) {
		writeError(w, http.StatusBadRequest, "bad_template", "未知的页面模板")
		return
	}
	c.Template = req.Template
	c.Pinned = req.Pinned
	c.Featured = req.Featured
	if req.Access != "" {
		c.Access = normalizeAccess(req.Access)
	}
	if v := strings.TrimSpace(req.Lang); v != "" {
		c.Lang = v
	}
	c.CustomType = strings.TrimSpace(req.CustomType)
	if len(req.CustomFields) > 0 {
		c.CustomFields = req.CustomFields
	}
	c.ParentID = req.ParentID
	c.SortOrder = req.SortOrder
	c.Categories = s.loadTaxonomiesByIDs(r.Context(), req.CategoryIDs, "category")
	c.Tags = s.loadTaxonomiesByIDs(r.Context(), req.TagIDs, "tag")
	if req.Slug != "" {
		c.Slug = strings.TrimSpace(req.Slug)
	}
	if req.Status != "" && req.Status != old.Status {
		if !auth.Can(userFrom(r).Role, auth.PermContentPublish) &&
			!(req.Status == model.ContentPublished && auth.Can(userFrom(r).Role, auth.PermContentSubmit) &&
				s.Store.Settings(r.Context())["workflow.enabled"] == "1") {
			writeError(w, http.StatusForbidden, "forbidden", "没有发布权限，无法改变状态")
			return
		}
		if req.Status == model.ContentScheduled {
			t, err := parseAPITime(req.ScheduledAt)
			if err != nil {
				writeError(w, http.StatusBadRequest, "bad_schedule", "定时发布时间格式不正确")
				return
			}
			c.ScheduledAt = &t
		}
		if s.wantReview(r.Context(), userFrom(r), req.Status) {
			c.Status = model.ContentDraft
		} else {
			c.Status = req.Status
		}
	}
	s.fillContentDerived(r.Context(), &c)
	if err := s.Store.UpdateContent(r.Context(), &c, req.Version, "编辑保存"); err != nil {
		if err == store.ErrConflict {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":   map[string]any{"code": "version_conflict", "message": "内容已被其他人修改"},
				"current": old,
			})
			return
		}
		storeErr(w, err)
		return
	}
	if saved, err := s.Store.ContentByID(r.Context(), c.ID); err == nil {
		c = *saved
	}
	s.meiliSyncAsync(&c)
	if c.Status == model.ContentPublished {
		_ = s.Store.ClearReview(r.Context(), c.ID)
		s.notifyPublished(r.Context(), &c)
	} else if req.Status == model.ContentPublished && s.wantReview(r.Context(), userFrom(r), req.Status) {
		_ = s.beginReview(r.Context(), userFrom(r), &c, "")
		c.ReviewState = StatusPendingReview
	}
	s.audit(r, "content.update", c.Type, c.ID, "更新《"+c.Title+"》")
	if s.Plugins != nil {
		s.Plugins.AfterSave(r.Context(), &c, false)
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) notifyPublished(ctx context.Context, c *model.Content) {
	if s.Plugins != nil {
		s.Plugins.AfterPublish(ctx, c)
	}
	s.emit("content.published", map[string]any{
		"id": c.ID, "title": c.Title, "slug": c.Slug, "type": c.Type, "url": c.URL(),
	})
	s.notifyIMEvent(ctx, "publish", c.Title+" · "+c.URL())
	s.enqueueWebmentionSend(ctx, c.ID)
}

func (s *Server) apiContentDelete(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	u := userFrom(r)
	if qBool(r, "purge") {
		if !auth.Can(u.Role, auth.PermContentPurge) {
			writeError(w, http.StatusForbidden, "forbidden", "只有管理员可以永久删除")
			return
		}
		s.Store.RemoveFromIndex(r.Context(), c.ID)
		if err := s.Store.PurgeContent(r.Context(), c.ID); err != nil {
			storeErr(w, err)
			return
		}
		s.meiliDeleteAsync(c.ID)
		s.audit(r, "content.purge", c.Type, c.ID, "永久删除《"+c.Title+"》")
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if !auth.Can(u.Role, auth.PermContentDelete) || !s.canEdit(r, c) {
		writeError(w, http.StatusForbidden, "forbidden", "没有删除权限")
		return
	}
	if lock, conflict := s.contentLockConflict(r.Context(), r, c.ID); conflict {
		writeLockConflict(w, lock)
		return
	}
	if err := s.Store.SetContentStatus(r.Context(), c.ID, model.ContentTrash); err != nil {
		storeErr(w, err)
		return
	}
	s.meiliDeleteAsync(c.ID)
	s.audit(r, "content.trash", c.Type, c.ID, "移入回收站《"+c.Title+"》")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiContentPublish(w http.ResponseWriter, r *http.Request) {
	s.changeStatus(w, r, model.ContentPublished)
}

func (s *Server) apiContentUnpublish(w http.ResponseWriter, r *http.Request) {
	s.changeStatus(w, r, model.ContentDraft)
}

func (s *Server) apiContentRestore(w http.ResponseWriter, r *http.Request) {
	s.changeStatus(w, r, model.ContentDraft)
}

func (s *Server) changeStatus(w http.ResponseWriter, r *http.Request, status string) {
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	u := userFrom(r)
	if lock, conflict := s.contentLockConflict(r.Context(), r, c.ID); conflict {
		writeLockConflict(w, lock)
		return
	}
	if status == model.ContentPublished && !auth.Can(u.Role, auth.PermContentPublish) {
		writeError(w, http.StatusForbidden, "forbidden", "没有发布权限")
		return
	}
	if !s.canEdit(r, c) {
		writeError(w, http.StatusForbidden, "forbidden", "只能操作自己的内容")
		return
	}
	if err := s.Store.SetContentStatus(r.Context(), c.ID, status); err != nil {
		storeErr(w, err)
		return
	}
	c.Status = status
	s.meiliSyncAsync(c)
	if status != model.ContentPublished {
		_ = s.Store.ClearReview(r.Context(), c.ID)
	}
	if status == model.ContentPublished {
		s.notifyPublished(r.Context(), c)
		s.audit(r, "content.publish", c.Type, c.ID, "发布《"+c.Title+"》")
	} else {
		s.audit(r, "content.unpublish", c.Type, c.ID, "下线《"+c.Title+"》")
	}
	if saved, err := s.Store.ContentByID(r.Context(), c.ID); err == nil {
		writeJSON(w, http.StatusOK, saved)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) apiContentSchedule(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if !s.canEdit(r, c) || !auth.Can(userFrom(r).Role, auth.PermContentPublish) {
		writeError(w, http.StatusForbidden, "forbidden", "没有定时发布权限")
		return
	}
	var req struct {
		ScheduledAt string `json:"scheduled_at"`
		Version     int    `json:"version"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	t, err := parseAPITime(req.ScheduledAt)
	if err != nil || t.Before(time.Now().Add(-time.Minute)) {
		writeError(w, http.StatusBadRequest, "bad_schedule", "请选择未来的时间")
		return
	}
	c.ScheduledAt = &t
	c.Status = model.ContentScheduled
	if err := s.Store.UpdateContent(r.Context(), c, req.Version, "设置定时发布"); err != nil {
		storeErr(w, err)
		return
	}
	s.meiliDeleteAsync(c.ID)
	s.audit(r, "content.schedule", c.Type, c.ID, "定时发布《"+c.Title+"》于 "+t.Format("2006-01-02 15:04"))
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) apiContentPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ContentRaw string `json:"content_raw"`
		Title      string `json:"title"`
		Slug       string `json:"slug"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"html": s.renderBody(r.Context(), req.ContentRaw, req.Title, req.Slug)})
}

func (s *Server) apiRevisionList(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListRevisions(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, rev := range items {
		out = append(out, map[string]any{
			"id": rev.ID, "version": rev.Version, "title": rev.Title,
			"author_name": rev.AuthorName, "change_summary": rev.ChangeSummary,
			"created_at": rev.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) apiRevisionGet(w http.ResponseWriter, r *http.Request) {
	rev, err := s.Store.Revision(r.Context(), chi.URLParam(r, "rev"))
	if err != nil || rev.ContentID != chi.URLParam(r, "id") {
		writeError(w, http.StatusNotFound, "not_found", "版本不存在")
		return
	}
	writeJSON(w, http.StatusOK, rev)
}

func (s *Server) apiRevisionRestore(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if !s.canEdit(r, c) {
		writeError(w, http.StatusForbidden, "forbidden", "只能回滚自己的内容")
		return
	}
	rev, err := s.Store.Revision(r.Context(), chi.URLParam(r, "rev"))
	if err != nil || rev.ContentID != c.ID {
		writeError(w, http.StatusNotFound, "not_found", "版本不存在")
		return
	}
	c.Title = rev.Title
	c.ContentRaw = rev.ContentRaw
	c.Excerpt = ""
	s.fillContentDerived(r.Context(), c)
	if err := s.Store.UpdateContent(r.Context(), c, c.Version, "回滚到版本 v"+strconv.Itoa(rev.Version)); err != nil {
		storeErr(w, err)
		return
	}
	s.meiliSyncAsync(c)
	s.audit(r, "content.rollback", c.Type, c.ID, "回滚《"+c.Title+"》到 v"+strconv.Itoa(rev.Version))
	if saved, err := s.Store.ContentByID(r.Context(), c.ID); err == nil {
		writeJSON(w, http.StatusOK, saved)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) apiPagesTree(w http.ResponseWriter, r *http.Request) {
	pages, err := s.Store.AllPagesAdmin(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	byID := map[string]*model.Content{}
	for _, p := range pages {
		p.Children = nil
		byID[p.ID] = p
	}
	var roots []*model.Content
	for _, p := range pages {
		if p.ParentID != "" {
			if parent, ok := byID[p.ParentID]; ok {
				parent.Children = append(parent.Children, p)
				continue
			}
		}
		roots = append(roots, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": roots})
}

func (s *Server) apiPageMove(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil || c.Type != "page" {
		writeError(w, http.StatusNotFound, "not_found", "页面不存在")
		return
	}
	if !s.canEdit(r, c) {
		writeError(w, http.StatusForbidden, "forbidden", "没有权限")
		return
	}
	var req struct {
		ParentID  string `json:"parent_id"`
		SortOrder int    `json:"sort_order"`
		Version   int    `json:"version"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	// prevent cycles: the new parent must not be a descendant of c
	parent := req.ParentID
	for depth := 0; parent != "" && depth < 32; depth++ {
		if parent == c.ID {
			writeError(w, http.StatusBadRequest, "cycle", "不能把页面移动到自己的子页面下")
			return
		}
		p, err := s.Store.ContentByID(r.Context(), parent)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_parent", "父页面不存在")
			return
		}
		parent = p.ParentID
	}
	c.ParentID = req.ParentID
	c.SortOrder = req.SortOrder
	if err := s.Store.UpdateContent(r.Context(), c, req.Version, "调整页面结构"); err != nil {
		storeErr(w, err)
		return
	}
	s.meiliSyncAsync(c)
	s.audit(r, "page.move", "page", c.ID, "移动页面《"+c.Title+"》")
	writeJSON(w, http.StatusOK, c)
}
