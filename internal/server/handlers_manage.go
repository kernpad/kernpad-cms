package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/media"
	"kernpad/internal/model"
	"kernpad/internal/storage"
	"kernpad/internal/store"
	"kernpad/internal/theme"
)

// --- taxonomy ---

func (s *Server) apiTaxonomyList(w http.ResponseWriter, r *http.Request) {
	kind := qStr(r, "kind")
	if kind == "" {
		kind = "category"
	}
	items, err := s.Store.ListTaxonomy(r.Context(), kind, true)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type taxonomyReq struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	ParentID    string `json:"parent_id"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
}

func (s *Server) apiTaxonomyCreate(w http.ResponseWriter, r *http.Request) {
	var req taxonomyReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.Kind == "" {
		req.Kind = "category"
	}
	if req.Kind != "category" && req.Kind != "tag" && req.Kind != "series" {
		writeError(w, http.StatusBadRequest, "bad_kind", "分类类型不正确")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name_required", "名称不能为空")
		return
	}
	t := &model.Taxonomy{Kind: req.Kind, Name: strings.TrimSpace(req.Name), Slug: strings.TrimSpace(req.Slug),
		ParentID: req.ParentID, Description: req.Description, SortOrder: req.SortOrder}
	if t.Slug == "" {
		t.Slug = slugifyName(t.Name)
	}
	if err := s.Store.CreateTaxonomy(r.Context(), t); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "taxonomy.create", req.Kind, t.ID, "新建"+req.Kind+"《"+t.Name+"》")
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) apiTaxonomyUpdate(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.TaxonomyByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	var req taxonomyReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		t.Name = strings.TrimSpace(req.Name)
	}
	if req.Slug != "" {
		t.Slug = strings.TrimSpace(req.Slug)
	}
	t.Description = req.Description
	t.SortOrder = req.SortOrder
	t.ParentID = req.ParentID
	if err := s.Store.UpdateTaxonomy(r.Context(), t); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "taxonomy.update", t.Kind, t.ID, "更新"+t.Kind+"《"+t.Name+"》")
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) apiTaxonomyDelete(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.TaxonomyByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if err := s.Store.DeleteTaxonomy(r.Context(), t.ID); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "taxonomy.delete", t.Kind, t.ID, "删除"+t.Kind+"《"+t.Name+"》")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- media ---

func (s *Server) apiMediaList(w http.ResponseWriter, r *http.Request) {
	page, size := pageParams(r, 24)
	unused := qBool(r, "unused")
	items, total, err := s.Store.ListMediaIn(r.Context(), qStr(r, "q"), qStr(r, "kind"), qStr(r, "folder"), unused, page, size)
	if err != nil {
		storeErr(w, err)
		return
	}
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	counts, _ := s.Store.MediaRefCounts(r.Context(), ids)
	cfg := s.storageConfig(r)
	for i := range items {
		items[i].URL = s.Store.MediaURL(r.Context(), items[i].ID)
		mediaVariants(cfg, &items[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "page_size": size, "refs": counts})
}

func (s *Server) apiMediaFolders(w http.ResponseWriter, r *http.Request) {
	folders, err := s.Store.MediaFolders(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": folders})
}

func (s *Server) apiMediaUpload(w http.ResponseWriter, r *http.Request) {
	if !auth.Can(userFrom(r).Role, auth.PermMediaManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有媒体管理权限")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxMediaBytes+8<<20)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "too_large", "文件过大或上传格式不正确")
		return
	}
	f, fh, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "请选择要上传的文件")
		return
	}
	defer f.Close()
	if media.KindFor(fh.Filename) == "" {
		writeError(w, http.StatusUnsupportedMediaType, "bad_type", "不支持该文件类型")
		return
	}
	if err := s.checkMediaQuota(r.Context(), userFrom(r), fh.Size); err != nil {
		writeError(w, http.StatusTooManyRequests, "quota_exceeded", err.Error())
		return
	}
	raw, err := io.ReadAll(io.LimitReader(f, media.MaxMediaBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "upload_failed", "读取上传文件失败")
		return
	}
	if s.rejectIfUnsafe(w, r, raw) {
		return
	}
	res, err := media.Save(s.Cfg.MediaDir, fh.Filename, fh.Size, bytes.NewReader(raw), time.Now().Format("2006/01"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "upload_failed", err.Error())
		return
	}
	full := filepath.Join(s.Cfg.MediaDir, filepath.FromSlash(res.Rel))
	if res.Mime == "image/jpeg" && res.Size <= 32<<20 {
		if data, err := os.ReadFile(full); err == nil {
			if stripped, changed := media.StripEXIF(data); changed {
				if err := os.WriteFile(full, stripped, 0o644); err == nil {
					res.Size = int64(len(stripped))
				}
			}
		}
	}
	sum := ""
	if res.Size <= 32<<20 {
		if data, err := os.ReadFile(full); err == nil {
			h := sha256.Sum256(data)
			sum = hex.EncodeToString(h[:])
		}
	}
	m := &model.Media{
		Name: res.Name, Path: res.Rel, Mime: res.Mime, Size: res.Size,
		Width: res.Width, Height: res.Height, SHA256: sum,
		Alt: r.FormValue("alt"), CreatedBy: userFrom(r).ID,
	}
	if err := s.Store.CreateMedia(r.Context(), m); err != nil {
		storeErr(w, err)
		return
	}
	m.URL = "/media/" + m.Path
	s.audit(r, "media.upload", "media", m.ID, "上传 "+m.Name)
	s.enqueueTranscode(r.Context(), m)
	writeJSON(w, http.StatusCreated, m)
}

func (s *Server) apiMediaUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Alt    string  `json:"alt"`
		Name   string  `json:"name"`
		Folder *string `json:"folder"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	m, err := s.Store.MediaByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if err := s.Store.UpdateMediaAlt(r.Context(), m.ID, req.Alt); err != nil {
		storeErr(w, err)
		return
	}
	m.Alt = req.Alt
	if req.Folder != nil {
		if err := s.Store.SetMediaFolder(r.Context(), m.ID, *req.Folder); err != nil {
			storeErr(w, err)
			return
		}
		m.Folder = *req.Folder
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) apiMediaGet(w http.ResponseWriter, r *http.Request) {
	m, err := s.Store.MediaByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	refs, _ := s.Store.MediaRefContents(r.Context(), m.ID)
	writeJSON(w, http.StatusOK, map[string]any{"media": m, "references": refs})
}

func (s *Server) apiMediaDelete(w http.ResponseWriter, r *http.Request) {
	m, err := s.Store.DeleteMedia(r.Context(), chi.URLParam(r, "id"))
	if err == store.ErrMediaInUse {
		refs, _ := s.Store.MediaRefContents(r.Context(), chi.URLParam(r, "id"))
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":      map[string]any{"code": "media_in_use", "message": "该文件仍被内容引用，请先移除引用"},
			"references": refs,
		})
		return
	}
	if err != nil {
		storeErr(w, err)
		return
	}
	_ = media.Delete(s.Cfg.MediaDir, m.Path)
	_ = media.Delete(s.Cfg.MediaDir, strings.TrimSuffix(m.Path, filepath.Ext(m.Path))+".thumb.jpg")
	_ = media.Delete(s.Cfg.MediaDir, strings.TrimSuffix(m.Path, filepath.Ext(m.Path))+".og.jpg")
	if cfg := s.storageConfig(r); cfg.Enabled() && strings.HasPrefix(m.Path, strings.Trim(cfg.PathPrefix, "/")+"/") {
		for _, k := range []string{m.Path, m.Path + ".webp", m.Path + ".thumb.jpg"} {
			if _, err := s.Store.CreateJob(r.Context(), "storage.delete",
				map[string]any{"key": k, "attempt": 0}, time.Now()); err != nil {
				s.Logger.Warn("enqueue storage delete failed", "key", k, "err", err)
			}
		}
	}
	s.audit(r, "media.delete", "media", m.ID, "删除 "+m.Name)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- comments ---

func (s *Server) apiCommentList(w http.ResponseWriter, r *http.Request) {
	page, size := pageParams(r, 20)
	status := qStr(r, "status")
	if status == "all" {
		status = ""
	}
	items, total, err := s.Store.ListComments(r.Context(), status, page, size)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "page_size": size})
}

func (s *Server) apiCommentStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	switch req.Status {
	case "approved", "pending", "spam", "trash":
	default:
		writeError(w, http.StatusBadRequest, "bad_status", "评论状态不正确")
		return
	}
	id := chi.URLParam(r, "id")
	if err := s.Store.SetCommentStatus(r.Context(), id, req.Status); err != nil {
		storeErr(w, err)
		return
	}
	if req.Status == "approved" {
		s.notifyVisitorComment(id)
		if cm, err := s.Store.CommentByID(r.Context(), id); err == nil {
			if c, err := s.Store.ContentByID(r.Context(), cm.ContentID); err == nil {
				go s.notifyCommentSubscribers(context.Background(), c, cm)
			}
		}
	}
	s.audit(r, "comment.status", "comment", chi.URLParam(r, "id"), "评论标记为 "+req.Status)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiCommentDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteComment(r.Context(), chi.URLParam(r, "id")); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "comment.delete", "comment", chi.URLParam(r, "id"), "删除评论")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- users ---

func (s *Server) apiUserList(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListUsers(r.Context(), qStr(r, "q"), 200)
	if err != nil {
		storeErr(w, err)
		return
	}
	for i := range items {
		if items[i].AvatarID != "" {
			items[i].AvatarURL = s.Store.MediaURL(r.Context(), items[i].AvatarID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type userReq struct {
	Username    string `json:"username"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
	Role        string `json:"role"`
	Status      string `json:"status"`
	Bio         string `json:"bio"`
}

func (s *Server) apiUserCreate(w http.ResponseWriter, r *http.Request) {
	var req userReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if !usernameRe.MatchString(req.Username) {
		writeError(w, http.StatusBadRequest, "bad_username", "用户名需为 3-32 位字母、数字或 _ . -")
		return
	}
	if !auth.ValidRole(req.Role) || req.Role == model.RoleSuperAdmin {
		writeError(w, http.StatusBadRequest, "bad_role", "不能创建该角色")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_password", err.Error())
		return
	}
	u := &model.User{Username: req.Username, Email: req.Email, DisplayName: req.DisplayName,
		PasswordHash: hash, Role: req.Role, Status: "active", Bio: req.Bio}
	if err := s.Store.CreateUser(r.Context(), u); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "user.create", "user", u.ID, "新建用户 "+u.Username)
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) apiUserUpdate(w http.ResponseWriter, r *http.Request) {
	u, err := s.Store.UserByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	var req userReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.Role != "" && req.Role != u.Role {
		if !auth.ValidRole(req.Role) {
			writeError(w, http.StatusBadRequest, "bad_role", "角色不正确")
			return
		}
		if u.Role == model.RoleSuperAdmin && req.Role != model.RoleSuperAdmin {
			if n, _ := s.Store.CountSuperAdmins(r.Context()); n <= 1 {
				writeError(w, http.StatusBadRequest, "last_super_admin", "至少需要保留一名超级管理员")
				return
			}
		}
		u.Role = req.Role
	}
	if req.Email != "" {
		u.Email = req.Email
	}
	if req.DisplayName != "" {
		u.DisplayName = req.DisplayName
	}
	if req.Status == "active" || req.Status == "suspended" {
		u.Status = req.Status
	}
	u.Bio = req.Bio
	if err := s.Store.UpdateUser(r.Context(), u); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "user.update", "user", u.ID, "更新用户 "+u.Username)
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) apiUserDelete(w http.ResponseWriter, r *http.Request) {
	u, err := s.Store.UserByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if u.ID == userFrom(r).ID {
		writeError(w, http.StatusBadRequest, "self_delete", "不能删除自己")
		return
	}
	if err := s.Store.DeleteUser(r.Context(), u.ID); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "user.delete", "user", u.ID, "删除用户 "+u.Username)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiUserPassword(w http.ResponseWriter, r *http.Request) {
	u, err := s.Store.UserByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	var req struct {
		OldPassword string `json:"old_password"`
		Password    string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	self := u.ID == userFrom(r).ID
	if self && !auth.VerifyPassword(u.PasswordHash, req.OldPassword) {
		writeError(w, http.StatusBadRequest, "bad_old_password", "原密码不正确")
		return
	}
	if len([]rune(req.Password)) < 8 {
		writeError(w, http.StatusBadRequest, "bad_password", "密码至少 8 位")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_password", err.Error())
		return
	}
	if err := s.Store.UpdatePassword(r.Context(), u.ID, hash); err != nil {
		storeErr(w, err)
		return
	}
	if self {
		_ = s.Store.DeleteUserSessions(r.Context(), u.ID)
	}
	s.audit(r, "user.password", "user", u.ID, "重设密码 "+u.Username)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiProfileUpdate(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req struct {
		DisplayName *string `json:"display_name"`
		Bio         *string `json:"bio"`
		Email       *string `json:"email"`
		AvatarID    *string `json:"avatar_media_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.DisplayName != nil {
		name := strings.TrimSpace(*req.DisplayName)
		if name == "" {
			writeError(w, http.StatusBadRequest, "bad_request", "显示名不能为空")
			return
		}
		if len([]rune(name)) > 60 {
			writeError(w, http.StatusBadRequest, "bad_request", "显示名最多 60 个字符")
			return
		}
		u.DisplayName = name
	}
	if req.Bio != nil {
		bio := strings.TrimSpace(*req.Bio)
		if len([]rune(bio)) > 300 {
			writeError(w, http.StatusBadRequest, "bad_request", "个人简介最多 300 个字符")
			return
		}
		u.Bio = bio
	}
	if req.Email != nil {
		email := strings.TrimSpace(*req.Email)
		if email == "" {
			u.Email = ""
		} else {
			addr, err := mail.ParseAddress(email)
			if err != nil || !strings.EqualFold(addr.Address, email) || len(email) > 254 {
				writeError(w, http.StatusBadRequest, "bad_request", "邮箱格式不正确")
				return
			}
			if other, err := s.Store.UserByEmail(r.Context(), email); err == nil && other != nil && other.ID != u.ID {
				writeError(w, http.StatusConflict, "email_taken", "该邮箱已被其他账号使用")
				return
			}
			u.Email = email
		}
	}
	if req.AvatarID != nil {
		avatarID := strings.TrimSpace(*req.AvatarID)
		if avatarID == "" {
			u.AvatarID = ""
		} else {
			if _, err := s.Store.MediaByID(r.Context(), avatarID); err != nil {
				writeError(w, http.StatusBadRequest, "bad_request", "头像文件不存在")
				return
			}
			u.AvatarID = avatarID
		}
	}
	if err := s.Store.UpdateUser(r.Context(), u); err != nil {
		storeErr(w, err)
		return
	}
	s.attachUserAvatar(r.Context(), u)
	s.audit(r, "profile.update", "user", u.ID, "更新个人资料")
	writeJSON(w, http.StatusOK, u)
}

// attachUserAvatar resolves the profile avatar id to its public URL so the
// admin UI shows the real media path instead of guessing /media/<id>.
func (s *Server) attachUserAvatar(ctx context.Context, u *model.User) {
	if u == nil {
		return
	}
	if u.AvatarID != "" {
		u.AvatarURL = s.Store.MediaURL(ctx, u.AvatarID)
	} else {
		u.AvatarURL = ""
	}
}

func (s *Server) apiProfilePassword(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req struct {
		OldPassword string `json:"old_password"`
		Password    string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if !auth.VerifyPassword(u.PasswordHash, req.OldPassword) {
		writeError(w, http.StatusBadRequest, "bad_old_password", "原密码不正确")
		return
	}
	if len([]rune(req.Password)) < 8 {
		writeError(w, http.StatusBadRequest, "bad_password", "密码至少 8 位")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_password", err.Error())
		return
	}
	if err := s.Store.UpdatePassword(r.Context(), u.ID, hash); err != nil {
		storeErr(w, err)
		return
	}
	cur := sessionFrom(r)
	if cur != nil {
		_, _ = s.Store.DeleteOtherSessions(r.Context(), u.ID, cur.ID)
	} else {
		_ = s.Store.DeleteUserSessions(r.Context(), u.ID)
	}
	s.audit(r, "profile.password", "user", u.ID, "修改自己的密码")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- settings / menus / themes ---

var settingPrefixes = []string{"site.", "appearance.", "seo.", "beian.", "footer.", "comments.", "push.",
	"mail.", "mailin.", "security.", "cache.", "admin.", "integrations.", "plugins.", "ops.", "theme.", "log.", "acme.", "storage.", "site.maintenance", "widgets.", "market.", "auth.", "media.", "workflow.", "update.", "cdn.", "backup.", "ai.", "notifications.", "readers.", "oauth.", "search.", "forms.", "newsletter.", "privacy.", "sso.", "saml.", "webmention.", "leader.", "dr."}

// maskedSettingValue is sent to clients without settings:write in place of
// secrets such as SMTP passwords, storage keys or AI API keys.
const maskedSettingValue = "********"

// isSecretSetting reports whether a settings key must never leave the server
// in clear text for non-privileged users.
func isSecretSetting(key string) bool {
	return store.IsSecretSettingKey(key)
}

func (s *Server) apiSettingsGet(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	st := s.Store.Settings(r.Context())
	if u == nil || !auth.Can(u.Role, auth.PermSettingsWrite) {
		safe := make(map[string]string, len(st))
		for k, v := range st {
			if v != "" && isSecretSetting(k) {
				safe[k] = maskedSettingValue
				continue
			}
			safe[k] = v
		}
		st = safe
	}
	active := s.activeThemeID(r.Context())
	primary := decodeLinks(st["menu.primary"])
	footer := decodeLinks(st["menu.footer"])
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": st,
		"themes":   s.themeSummaries(active),
		"menus":    map[string]any{"primary": primary, "footer": footer},
	})
}

func (s *Server) apiSettingsPut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Settings map[string]string `json:"settings"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	clean := map[string]string{}
	for k, v := range req.Settings {
		if v == maskedSettingValue {
			continue // value came back masked; keep the stored secret
		}
		clean[k] = v
	}
	req.Settings = clean
	for k, v := range req.Settings {
		if len(k) > 80 || !allowedSetting(k) {
			continue
		}
		v = strings.TrimSpace(strings.ReplaceAll(v, "\x00", ""))
		limit := 8000
		if k == "theme.custom_css" || k == "theme.custom_js" {
			limit = 60000
		}
		if len(v) > limit {
			v = v[:limit]
		}
		clean[k] = v
	}
	if len(clean) == 0 {
		writeError(w, http.StatusBadRequest, "no_valid_settings", "没有可保存的设置项")
		return
	}
	if err := s.validateOutboundSettings(r.Context(), clean); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "bad_outbound", err.Error())
		return
	}
	if err := s.Store.SetSettings(r.Context(), clean); err != nil {
		storeErr(w, err)
		return
	}
	s.invalidateMaintenance()
	if cfg := storage.FromSettings(s.Store.Settings(r.Context())); cfg.Enabled() && cfg.Ready() {
		s.Store.MediaBaseURL = cfg.BaseURL()
	} else {
		s.Store.MediaBaseURL = ""
	}
	s.audit(r, "settings.update", "settings", "", "更新 "+strconv.Itoa(len(clean))+" 项设置")
	writeJSON(w, http.StatusOK, map[string]any{"settings": s.Store.Settings(r.Context())})
}

func allowedSetting(k string) bool {
	for _, p := range settingPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}

func (s *Server) apiMenusGet(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Settings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"primary": decodeLinks(st["menu.primary"]),
		"footer":  decodeLinks(st["menu.footer"]),
	})
}

func (s *Server) apiMenusPut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Primary []struct {
			Label string `json:"label"`
			URL   string `json:"url"`
		} `json:"primary"`
		Footer []struct {
			Label string `json:"label"`
			URL   string `json:"url"`
		} `json:"footer"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	toLinks := func(n int) []string { return nil }
	_ = toLinks
	primary := make([]map[string]string, 0, len(req.Primary))
	for _, l := range req.Primary {
		if !validLink(l.URL) || strings.TrimSpace(l.Label) == "" {
			continue
		}
		primary = append(primary, map[string]string{"label": strings.TrimSpace(l.Label), "url": l.URL})
		if len(primary) >= 30 {
			break
		}
	}
	footer := make([]map[string]string, 0, len(req.Footer))
	for _, l := range req.Footer {
		if !validLink(l.URL) || strings.TrimSpace(l.Label) == "" {
			continue
		}
		footer = append(footer, map[string]string{"label": strings.TrimSpace(l.Label), "url": l.URL})
		if len(footer) >= 30 {
			break
		}
	}
	pj, _ := json.Marshal(primary)
	fj, _ := json.Marshal(footer)
	if err := s.Store.SetSettings(r.Context(), map[string]string{"menu.primary": string(pj), "menu.footer": string(fj)}); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "menus.update", "settings", "", "更新导航菜单")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func validLink(u string) bool {
	u = strings.TrimSpace(u)
	if u == "" || len(u) > 500 {
		return false
	}
	if strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") {
		return true
	}
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "mailto:")
}

func (s *Server) apiThemeList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": s.themeSummaries(s.activeThemeID(r.Context()))})
}

func (s *Server) apiThemeActivate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	t := s.Themes.Get(id)
	if t == nil {
		writeError(w, http.StatusNotFound, "theme_not_found", "主题不存在")
		return
	}
	if err := s.Store.SetSettings(r.Context(), map[string]string{"appearance.theme": id}); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "theme.activate", "theme", id, "启用主题 "+t.Name)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "theme": id})
}

func (s *Server) apiThemeRestore(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if s.Themes.Get(id) == nil {
		writeError(w, http.StatusNotFound, "theme_not_found", "主题不存在")
		return
	}
	if err := s.Themes.RestoreBuiltin(id); err != nil {
		writeError(w, http.StatusBadRequest, "theme_restore_failed", err.Error())
		return
	}
	// Reload so the next render uses the restored templates.
	if set, err := theme.Load(s.ThemeFS, s.Cfg.DataDir+"/themes"); err == nil {
		s.Themes = set
		if s.Render != nil {
			s.Render.Themes = set
		}
	}
	s.audit(r, "theme.restore", "theme", id, "恢复内置主题文件 "+id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
