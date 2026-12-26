package server

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/auth"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

type bulkReq struct {
	IDs            []string `json:"ids"`
	Action         string   `json:"action"`
	TaxonomyID     string   `json:"taxonomy_id"`
	CategoryID     string   `json:"categoryId"`
	TagIDs         []string `json:"tag_ids"`
	TagIDsCamel    []string `json:"tagIds"`
	SEOTitle       *string  `json:"seo_title"`
	SEODescription *string  `json:"seo_description"`
}

// apiContentBulk applies one action to many contents. Each id is still
// permission-checked individually so bulk operations cannot escalate access.
func (s *Server) apiContentBulk(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req bulkReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.CategoryID != "" {
		req.TaxonomyID = req.CategoryID
	}
	if len(req.TagIDsCamel) > 0 {
		req.TagIDs = req.TagIDsCamel
	}
	// Cleanup actions operate on the whole trash bin and do not require a
	// selection. They are handled before the normal id validation below.
	if req.Action == "empty_trash" || req.Action == "purge_expired" {
		if !auth.Can(u.Role, auth.PermContentPurge) {
			writeError(w, http.StatusForbidden, "forbidden", "没有彻底删除的权限")
			return
		}
		var before *time.Time
		label := "清空回收站"
		if req.Action == "purge_expired" {
			days := 30
			if v := strings.TrimSpace(s.Store.Settings(r.Context())["site.trash_retention_days"]); v != "" {
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					days = n
				}
			}
			t := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
			before = &t
			label = "清理过期回收站"
		}
		removed, err := s.Store.PurgeTrash(r.Context(), before)
		if err != nil {
			storeErr(w, err)
			return
		}
		for _, id := range removed {
			s.meiliDeleteAsync(id)
		}
		s.audit(r, "content.bulk."+req.Action, "trash", "", label+" "+strconv.Itoa(len(removed))+" 条")
		writeJSON(w, http.StatusOK, map[string]any{"affected": len(removed), "failed": []map[string]string{}, "removed": removed})
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "ids_required", "请选择要操作的内容")
		return
	}
	if len(req.IDs) > 200 {
		writeError(w, http.StatusBadRequest, "too_many", "单次最多操作 200 条")
		return
	}
	var needPerm string
	switch req.Action {
	case "publish", "unpublish":
		needPerm = auth.PermContentPublish
	case "trash", "delete":
		needPerm = auth.PermContentDelete
	case "restore":
		needPerm = auth.PermContentUpdateOwn
	case "pin", "unpin", "feature", "unfeature":
		needPerm = auth.PermContentUpdateOwn
	case "move_category", "add_tags", "remove_tags", "set_seo":
		needPerm = auth.PermContentUpdateOwn
	default:
		writeError(w, http.StatusBadRequest, "bad_action", "不支持的批量操作")
		return
	}
	if !auth.Can(u.Role, needPerm) {
		writeError(w, http.StatusForbidden, "forbidden", "没有执行该操作的权限")
		return
	}
	if req.Action == "delete" && !auth.Can(u.Role, auth.PermContentPurge) {
		writeError(w, http.StatusForbidden, "forbidden", "没有彻底删除的权限")
		return
	}
	if req.Action == "move_category" {
		t, err := s.Store.TaxonomyByID(r.Context(), req.TaxonomyID)
		if err != nil || t.Kind != "category" {
			writeError(w, http.StatusBadRequest, "bad_category", "分类不存在")
			return
		}
	}
	if req.Action == "add_tags" {
		if len(req.TagIDs) == 0 {
			writeError(w, http.StatusBadRequest, "tags_required", "请选择要添加的标签")
			return
		}
		for _, id := range req.TagIDs {
			t, err := s.Store.TaxonomyByID(r.Context(), id)
			if err != nil || t.Kind != "tag" {
				writeError(w, http.StatusBadRequest, "bad_tag", "标签不存在")
				return
			}
		}
	}
	if req.Action == "remove_tags" {
		if len(req.TagIDs) == 0 {
			writeError(w, http.StatusBadRequest, "tags_required", "请选择要移除的标签")
			return
		}
		for _, id := range req.TagIDs {
			t, err := s.Store.TaxonomyByID(r.Context(), id)
			if err != nil || t.Kind != "tag" {
				writeError(w, http.StatusBadRequest, "bad_tag", "标签不存在")
				return
			}
		}
	}
	if req.Action == "set_seo" && req.SEOTitle == nil && req.SEODescription == nil {
		writeError(w, http.StatusBadRequest, "seo_required", "请填写要更新的 SEO 标题或描述")
		return
	}

	done := 0
	var failed []map[string]string
	for _, id := range req.IDs {
		c, err := s.Store.ContentByID(r.Context(), id)
		if err != nil {
			failed = append(failed, map[string]string{"id": id, "error": "not_found"})
			continue
		}
		if !s.canEdit(r, c) {
			failed = append(failed, map[string]string{"id": id, "error": "forbidden"})
			continue
		}
		if lock, conflict := s.contentLockConflict(r.Context(), r, c.ID); conflict {
			failed = append(failed, map[string]string{"id": id, "error": "locked_by_" + lock.UserName})
			continue
		}
		var opErr error
		switch req.Action {
		case "publish":
			if c.Status == model.ContentTrash {
				opErr = store.ErrConflict
			} else {
				opErr = s.Store.SetContentStatus(r.Context(), id, model.ContentPublished)
				if opErr == nil {
					s.notifyPublished(r.Context(), c)
				}
			}
		case "unpublish":
			opErr = s.Store.SetContentStatus(r.Context(), id, model.ContentDraft)
		case "trash":
			opErr = s.Store.SetContentStatus(r.Context(), id, model.ContentTrash)
		case "restore":
			opErr = s.Store.SetContentStatus(r.Context(), id, model.ContentDraft)
		case "delete":
			opErr = s.Store.PurgeContent(r.Context(), id)
		case "pin", "unpin":
			v := req.Action == "pin"
			opErr = s.Store.SetContentFlags(r.Context(), id, &v, nil)
		case "feature", "unfeature":
			v := req.Action == "feature"
			opErr = s.Store.SetContentFlags(r.Context(), id, nil, &v)
		case "move_category":
			opErr = s.Store.SetContentCategory(r.Context(), id, req.TaxonomyID)
		case "add_tags":
			opErr = s.Store.AddContentTags(r.Context(), id, req.TagIDs)
		case "remove_tags":
			opErr = s.Store.RemoveContentTags(r.Context(), id, req.TagIDs)
		case "set_seo":
			if req.SEOTitle != nil {
				v := strings.TrimSpace(*req.SEOTitle)
				v = strings.ReplaceAll(v, "{title}", c.Title)
				v = strings.ReplaceAll(v, "{excerpt}", c.Excerpt)
				c.SEOTitle = v
			}
			if req.SEODescription != nil {
				v := strings.TrimSpace(*req.SEODescription)
				v = strings.ReplaceAll(v, "{title}", c.Title)
				v = strings.ReplaceAll(v, "{excerpt}", c.Excerpt)
				c.SEODescription = v
			}
			opErr = s.Store.UpdateContent(r.Context(), c, c.Version, "批量 SEO 更新")
		}
		if opErr != nil {
			failed = append(failed, map[string]string{"id": id, "error": opErr.Error()})
			continue
		}
		switch req.Action {
		case "delete":
			s.meiliDeleteAsync(id)
		case "publish", "unpublish", "trash", "restore", "add_tags", "remove_tags", "set_seo":
			if fresh, ferr := s.Store.ContentByID(r.Context(), id); ferr == nil {
				s.meiliSyncAsync(fresh)
			}
		}
		done++
	}
	target := "bulk"
	if done == 1 && len(req.IDs) == 1 {
		target = req.IDs[0]
	}
	s.audit(r, "content.bulk."+req.Action, target, strings.Join(req.IDs, ","), "批量"+req.Action+" "+strconv.Itoa(done)+" 条")
	writeJSON(w, http.StatusOK, map[string]any{"affected": done, "failed": failed})
}
