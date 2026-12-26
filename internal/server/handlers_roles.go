package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/model"
)

var roleIDRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

func roleNames() map[string]string {
	out := map[string]string{}
	for _, r := range auth.Roles() {
		out[r] = auth.RoleLabel(r)
	}
	return out
}

func isBuiltinRole(id string) bool {
	switch id {
	case model.RoleSuperAdmin, model.RoleAdmin, model.RoleEditor, model.RoleAuthor, model.RoleContrib, model.RoleSubscriber:
		return true
	}
	return false
}

func (s *Server) apiRolesGet(w http.ResponseWriter, r *http.Request) {
	if u := userFrom(r); u == nil || !(auth.Can(u.Role, auth.PermUserManage) || auth.Can(u.Role, auth.PermSettingsWrite)) {
		writeError(w, http.StatusForbidden, "forbidden", "没有查看角色的权限")
		return
	}
	perms := auth.AllPermissions()
	sort.Strings(perms)
	writeJSON(w, http.StatusOK, map[string]any{
		"roles":        auth.Roles(),
		"role_names":   roleNames(),
		"custom_roles": auth.CustomRoles(),
		"permissions":  perms,
		"matrix":       auth.Matrix(),
	})
}

func (s *Server) apiRolesPut(w http.ResponseWriter, r *http.Request) {
	if !auth.Can(userFrom(r).Role, auth.PermUserManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有管理用户的权限")
		return
	}
	var req struct {
		Matrix map[string]map[string]bool `json:"matrix"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", "权限矩阵格式不正确")
		return
	}
	valid := map[string]bool{}
	for _, p := range auth.AllPermissions() {
		valid[p] = true
	}
	knownRoles := map[string]bool{}
	for _, role := range auth.Roles() {
		knownRoles[role] = true
	}
	out := map[string][]string{}
	for role, perms := range req.Matrix {
		if role == "super_admin" || !knownRoles[role] {
			continue
		}
		list := []string{}
		for p, on := range perms {
			if on && valid[p] {
				list = append(list, p)
			}
		}
		out[role] = list
	}
	raw, err := json.Marshal(out)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_matrix", err.Error())
		return
	}
	if err := s.Store.SetSettings(r.Context(), map[string]string{"auth.role_perms": string(raw)}); err != nil {
		storeErr(w, err)
		return
	}
	if err := auth.SetOverrides(string(raw)); err != nil {
		writeError(w, http.StatusBadRequest, "bad_matrix", err.Error())
		return
	}
	s.audit(r, "roles.update", "settings", "", "更新角色权限矩阵")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "matrix": auth.Matrix()})
}

// apiRoleUpsert creates or updates a custom role.
func (s *Server) apiRoleUpsert(w http.ResponseWriter, r *http.Request) {
	if !auth.Can(userFrom(r).Role, auth.PermUserManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有管理用户的权限")
		return
	}
	var req struct {
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Perms       []string `json:"perms"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	id := strings.ToLower(strings.TrimSpace(req.ID))
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name_required", "角色名称不能为空")
		return
	}
	if id == "" {
		raw := strings.ToLower(randomToken(6))
		var sb strings.Builder
		for _, ch := range raw {
			if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
				sb.WriteRune(ch)
			}
		}
		id = "custom_" + sb.String()
	}
	if !roleIDRe.MatchString(id) || isBuiltinRole(id) {
		writeError(w, http.StatusBadRequest, "bad_role_id", "角色标识只能用小写字母、数字、_ 和 -，且不能与内置角色重名")
		return
	}
	if len(name) > 60 {
		name = name[:60]
	}
	if len(req.Description) > 200 {
		req.Description = req.Description[:200]
	}
	valid := map[string]bool{}
	for _, p := range auth.AllPermissions() {
		valid[p] = true
	}
	perms := []string{}
	seen := map[string]bool{}
	for _, p := range req.Perms {
		if valid[p] && p != auth.PermSystemSuper && !seen[p] {
			seen[p] = true
			perms = append(perms, p)
		}
	}
	list := auth.CustomRoles()
	replaced := false
	for i := range list {
		if list[i].ID == id {
			list[i].Name = name
			list[i].Description = req.Description
			replaced = true
		}
	}
	if !replaced {
		list = append(list, auth.CustomRole{ID: id, Name: name, Description: req.Description})
	}
	rawRoles, err := auth.MarshalCustomRoles(list)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "encode_failed", err.Error())
		return
	}
	// merge permissions into auth.role_perms
	matrixRaw := s.Store.Settings(r.Context())["auth.role_perms"]
	matrix := map[string][]string{}
	if matrixRaw != "" {
		_ = json.Unmarshal([]byte(matrixRaw), &matrix)
	}
	matrix[id] = perms
	rawMatrix, err := json.Marshal(matrix)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "encode_failed", err.Error())
		return
	}
	if err := s.Store.SetSettings(r.Context(), map[string]string{"auth.custom_roles": rawRoles, "auth.role_perms": string(rawMatrix)}); err != nil {
		storeErr(w, err)
		return
	}
	_ = auth.SetCustomRoles(rawRoles)
	_ = auth.SetOverrides(string(rawMatrix))
	action := "roles.create"
	if replaced {
		action = "roles.custom_update"
	}
	s.audit(r, action, "role", id, "保存自定义角色 "+name)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "role": auth.CustomRole{ID: id, Name: name, Description: req.Description}, "roles": auth.Roles(), "role_names": roleNames(), "matrix": auth.Matrix()})
}

// apiRoleDelete removes a custom role that is not assigned to any user.
func (s *Server) apiRoleDelete(w http.ResponseWriter, r *http.Request) {
	if !auth.Can(userFrom(r).Role, auth.PermUserManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有管理用户的权限")
		return
	}
	id := chi.URLParam(r, "id")
	if !auth.IsCustomRole(id) {
		writeError(w, http.StatusBadRequest, "not_custom_role", "内置角色不能删除")
		return
	}
	if n, err := s.Store.CountUsersByRole(r.Context(), id); err == nil && n > 0 {
		writeError(w, http.StatusConflict, "role_in_use", "仍有用户使用该角色，请先调整这些用户的角色")
		return
	}
	list := auth.CustomRoles()
	next := make([]auth.CustomRole, 0, len(list))
	for _, r0 := range list {
		if r0.ID != id {
			next = append(next, r0)
		}
	}
	rawRoles, _ := auth.MarshalCustomRoles(next)
	matrixRaw := s.Store.Settings(r.Context())["auth.role_perms"]
	matrix := map[string][]string{}
	if matrixRaw != "" {
		_ = json.Unmarshal([]byte(matrixRaw), &matrix)
	}
	delete(matrix, id)
	rawMatrix, _ := json.Marshal(matrix)
	if err := s.Store.SetSettings(r.Context(), map[string]string{"auth.custom_roles": rawRoles, "auth.role_perms": string(rawMatrix)}); err != nil {
		storeErr(w, err)
		return
	}
	_ = auth.SetCustomRoles(rawRoles)
	_ = auth.SetOverrides(string(rawMatrix))
	s.audit(r, "roles.delete", "role", id, "删除自定义角色")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "roles": auth.Roles(), "role_names": roleNames(), "matrix": auth.Matrix()})
}
