package server

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"kernpad/internal/auth"
	"kernpad/internal/ids"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

const scimUserSchema = "urn:ietf:params:scim:schemas:core:2.0:User"

type scimName struct {
	Formatted string `json:"formatted,omitempty"`
}

type scimEmail struct {
	Value   string `json:"value"`
	Primary bool   `json:"primary,omitempty"`
	Type    string `json:"type,omitempty"`
}

type scimMeta struct {
	ResourceType string `json:"resourceType"`
	Location     string `json:"location,omitempty"`
	Created      string `json:"created,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
}

type scimUser struct {
	Schemas     []string    `json:"schemas"`
	ID          string      `json:"id"`
	ExternalID  string      `json:"externalId,omitempty"`
	UserName    string      `json:"userName"`
	Name        *scimName   `json:"name,omitempty"`
	DisplayName string      `json:"displayName,omitempty"`
	Emails      []scimEmail `json:"emails,omitempty"`
	Active      bool        `json:"active"`
	Meta        scimMeta    `json:"meta"`
}

type scimPatchOp struct {
	Schemas    []string `json:"schemas"`
	Operations []struct {
		Op    string `json:"op"`
		Path  string `json:"path"`
		Value any    `json:"value"`
	} `json:"Operations"`
}

// scimHandler serves the SCIM 2.0 /Users and /Groups endpoints used by identity
// providers (Okta, Azure AD/Entra ID, Feishu, ...) for user provisioning.
// Authentication is a static bearer token from sso.scim_token.
func (s *Server) scimHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		set := s.Store.Settings(r.Context())
		want := strings.TrimSpace(set["sso.scim_token"])
		if set["sso.scim_enabled"] != "1" || want == "" {
			writeError(w, http.StatusForbidden, "scim_disabled", "SCIM 未启用")
			return
		}
		got := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			writeError(w, http.StatusUnauthorized, "scim_unauthorized", "SCIM 令牌无效")
			return
		}
		w.Header().Set("Content-Type", "application/scim+json")
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/scim/v2")
		path = "/" + strings.Trim(path, "/")
		switch {
		case r.Method == http.MethodGet && path == "/ServiceProviderConfig":
			writeJSON(w, http.StatusOK, map[string]any{
				"schemas":        []string{"urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"},
				"patch":          map[string]any{"supported": true},
				"bulk":           map[string]any{"supported": false, "maxOperations": 0, "maxPayloadSize": 0},
				"filter":         map[string]any{"supported": true, "maxResults": 200},
				"changePassword": map[string]any{"supported": false},
				"sort":           map[string]any{"supported": false},
				"authenticationSchemes": []map[string]any{
					{"type": "oauthbearertoken", "name": "Bearer Token", "description": "Static SCIM token", "primary": true},
				},
			})
			return
		case r.Method == http.MethodGet && path == "/ResourceTypes":
			writeJSON(w, http.StatusOK, map[string]any{
				"schemas":      []string{"urn:ietf:params:scim:api:messages:2.0:ListResponse"},
				"totalResults": 2, "startIndex": 1, "itemsPerPage": 2,
				"Resources": []map[string]any{
					{"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:ResourceType"}, "id": "User", "name": "User", "endpoint": "/Users", "schema": scimUserSchema},
					{"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:ResourceType"}, "id": "Group", "name": "Group", "endpoint": "/Groups", "schema": "urn:ietf:params:scim:schemas:core:2.0:Group"},
				},
			})
			return
		case r.Method == http.MethodGet && path == "/Users":
			s.scimListUsers(w, r)
			return
		case r.Method == http.MethodPost && path == "/Users":
			s.scimCreateUser(w, r)
			return
		case strings.HasPrefix(path, "/Users/"):
			id := strings.TrimPrefix(path, "/Users/")
			s.scimUserByID(w, r, id)
			return
		case r.Method == http.MethodGet && path == "/Groups":
			s.scimListGroups(w, r)
			return
		case r.Method == http.MethodGet && strings.HasPrefix(path, "/Groups/"):
			s.scimGroupByID(w, r, strings.TrimPrefix(path, "/Groups/"))
			return
		default:
			writeError(w, http.StatusNotFound, "not_found", "SCIM endpoint not found")
			return
		}
	})
}

func scimUserFromModel(u *model.User, base string) scimUser {
	email := []scimEmail{}
	if u.Email != "" {
		email = append(email, scimEmail{Value: u.Email, Primary: true, Type: "work"})
	}
	return scimUser{
		Schemas: []string{scimUserSchema}, ID: u.ID, UserName: u.Username,
		Name: &scimName{Formatted: u.DisplayName}, DisplayName: u.DisplayName,
		Emails: email, Active: u.Status == "active",
		Meta: scimMeta{
			ResourceType: "User", Location: base + "/Users/" + u.ID,
			Created:      u.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
			LastModified: u.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		},
	}
}

func scimBaseURL(r *http.Request) string {
	return strings.TrimRight("http://"+r.Host+"/api/v1/scim/v2", "/")
}

func (s *Server) scimListUsers(w http.ResponseWriter, r *http.Request) {
	filter := strings.TrimSpace(r.URL.Query().Get("filter"))
	q := ""
	if filter != "" {
		// Support: userName eq "alice"
		parts := strings.SplitN(filter, " ", 3)
		if len(parts) == 3 && strings.EqualFold(parts[1], "eq") && strings.EqualFold(parts[0], "userName") {
			q = strings.Trim(parts[2], `"' `)
		}
	}
	users, err := s.Store.ListUsers(r.Context(), q, 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "scim_failed", err.Error())
		return
	}
	res := make([]scimUser, 0, len(users))
	if q != "" {
		for _, u := range users {
			if strings.EqualFold(u.Username, q) {
				res = append(res, scimUserFromModel(&u, scimBaseURL(r)))
			}
		}
	} else {
		for i := range users {
			res = append(res, scimUserFromModel(&users[i], scimBaseURL(r)))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"schemas":      []string{"urn:ietf:params:scim:api:messages:2.0:ListResponse"},
		"totalResults": len(res), "startIndex": 1, "itemsPerPage": len(res), "Resources": res,
	})
}

func (s *Server) scimCreateUser(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "scim_bad_request", err.Error())
		return
	}
	var in scimUser
	if err := json.Unmarshal(body, &in); err != nil {
		writeError(w, http.StatusBadRequest, "scim_bad_request", err.Error())
		return
	}
	username := strings.TrimSpace(in.UserName)
	if username == "" {
		writeError(w, http.StatusBadRequest, "scim_bad_request", "userName 必填")
		return
	}
	if _, err := s.Store.UserByUsername(r.Context(), username); err == nil {
		writeError(w, http.StatusConflict, "scim_conflict", "用户名已存在")
		return
	}
	email := ""
	for _, e := range in.Emails {
		if e.Value != "" {
			email = strings.TrimSpace(e.Value)
			if e.Primary {
				break
			}
		}
	}
	if email == "" {
		email = username + "@scim.local"
	}
	if _, err := s.Store.UserByEmail(r.Context(), email); err == nil {
		writeError(w, http.StatusConflict, "scim_conflict", "邮箱已存在")
		return
	}
	role := strings.TrimSpace(s.Store.Settings(r.Context())["sso.default_role"])
	if role == "" {
		role = model.RoleAuthor
	}
	if !validRoleName(role) {
		role = model.RoleAuthor
	}
	display := strings.TrimSpace(in.DisplayName)
	if display == "" && in.Name != nil {
		display = strings.TrimSpace(in.Name.Formatted)
	}
	if display == "" {
		display = username
	}
	hash, err := auth.HashPassword(auth.RandomToken(24))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "scim_failed", err.Error())
		return
	}
	now := store.ParseTime(store.Now())
	status := "active"
	var raw map[string]json.RawMessage
	if json.Unmarshal(body, &raw) == nil {
		if av, ok := raw["active"]; ok {
			var active bool
			if json.Unmarshal(av, &active) == nil && !active {
				status = "disabled"
			}
		}
	}
	u := &model.User{
		ID: ids.New(), Username: username, Email: email, PasswordHash: hash,
		DisplayName: display, Role: role, Status: status, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.Store.CreateUser(r.Context(), u); err != nil {
		writeError(w, http.StatusInternalServerError, "scim_failed", err.Error())
		return
	}
	s.audit(r, "scim.user.create", "user", u.ID, "SCIM 创建用户 "+u.Username)
	writeJSON(w, http.StatusCreated, scimUserFromModel(u, scimBaseURL(r)))
}

func (s *Server) scimUserByID(w http.ResponseWriter, r *http.Request, id string) {
	u, err := s.Store.UserByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "scim_not_found", "用户不存在")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, scimUserFromModel(u, scimBaseURL(r)))
	case http.MethodDelete:
		if u.Role == model.RoleSuperAdmin {
			if n, _ := s.Store.CountSuperAdmins(r.Context()); n <= 1 {
				writeError(w, http.StatusBadRequest, "scim_last_admin", "不能删除最后一个超级管理员")
				return
			}
		}
		if err := s.Store.DeleteUser(r.Context(), id); err != nil {
			writeError(w, http.StatusInternalServerError, "scim_failed", err.Error())
			return
		}
		s.audit(r, "scim.user.delete", "user", id, "SCIM 删除用户 "+u.Username)
		w.WriteHeader(http.StatusNoContent)
	case http.MethodPatch:
		var patch scimPatchOp
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&patch); err != nil {
			writeError(w, http.StatusBadRequest, "scim_bad_request", err.Error())
			return
		}
		changed := false
		for _, op := range patch.Operations {
			path := strings.ToLower(strings.TrimSpace(op.Path))
			switch path {
			case "active":
				b, _ := op.Value.(bool)
				if b {
					u.Status = "active"
				} else {
					u.Status = "disabled"
				}
				changed = true
			case "displayname", "name.formatted":
				if v, ok := op.Value.(string); ok && strings.TrimSpace(v) != "" {
					u.DisplayName = strings.TrimSpace(v)
					changed = true
				}
			case "username":
				if v, ok := op.Value.(string); ok && strings.TrimSpace(v) != "" {
					u.Username = strings.TrimSpace(v)
					changed = true
				}
			case "emails":
				if arr, ok := op.Value.([]any); ok && len(arr) > 0 {
					if m, ok := arr[0].(map[string]any); ok {
						if v, ok := m["value"].(string); ok && strings.TrimSpace(v) != "" {
							u.Email = strings.TrimSpace(v)
							changed = true
						}
					}
				}
			default:
				if path == "active" {
					changed = true
				}
			}
		}
		if !changed {
			writeError(w, http.StatusBadRequest, "scim_bad_request", "没有可应用的补丁操作")
			return
		}
		if err := s.Store.UpdateUser(r.Context(), u); err != nil {
			writeError(w, http.StatusInternalServerError, "scim_failed", err.Error())
			return
		}
		s.audit(r, "scim.user.update", "user", u.ID, "SCIM 更新用户 "+u.Username)
		writeJSON(w, http.StatusOK, scimUserFromModel(u, scimBaseURL(r)))
	default:
		writeError(w, http.StatusMethodNotAllowed, "scim_method", "method not allowed")
	}
}

func (s *Server) scimListGroups(w http.ResponseWriter, r *http.Request) {
	groups := []map[string]any{}
	for _, role := range []string{model.RoleSuperAdmin, model.RoleAdmin, model.RoleEditor, model.RoleAuthor, model.RoleSubscriber} {
		groups = append(groups, map[string]any{
			"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:Group"},
			"id":      role, "displayName": role,
			"meta": map[string]any{"resourceType": "Group", "location": scimBaseURL(r) + "/Groups/" + role},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"schemas":      []string{"urn:ietf:params:scim:api:messages:2.0:ListResponse"},
		"totalResults": len(groups), "startIndex": 1, "itemsPerPage": len(groups), "Resources": groups,
	})
}

func (s *Server) scimGroupByID(w http.ResponseWriter, r *http.Request, id string) {
	for _, role := range []string{model.RoleSuperAdmin, model.RoleAdmin, model.RoleEditor, model.RoleAuthor, model.RoleSubscriber} {
		if id == role {
			writeJSON(w, http.StatusOK, map[string]any{
				"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:Group"},
				"id":      role, "displayName": role,
				"meta": map[string]any{"resourceType": "Group", "location": scimBaseURL(r) + "/Groups/" + role},
			})
			return
		}
	}
	writeError(w, http.StatusNotFound, "scim_not_found", "分组不存在")
}

func validRoleName(role string) bool {
	switch role {
	case model.RoleSuperAdmin, model.RoleAdmin, model.RoleEditor, model.RoleAuthor, model.RoleSubscriber, model.RoleContrib:
		return true
	}
	return false
}
