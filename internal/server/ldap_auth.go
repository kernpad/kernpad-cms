package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"kernpad/internal/auth"
	"kernpad/internal/ids"
	"kernpad/internal/ldap"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

func ldapConfigFromSettings(set map[string]string) ldap.Config {
	return ldap.Config{
		URL:          strings.TrimSpace(set["security.ldap_url"]),
		BaseDN:       strings.TrimSpace(set["security.ldap_base_dn"]),
		BindDN:       strings.TrimSpace(set["security.ldap_bind_dn"]),
		BindPassword: set["security.ldap_bind_password"],
		UserFilter:   strings.TrimSpace(set["security.ldap_user_filter"]),
		AttrEmail:    strings.TrimSpace(set["security.ldap_attr_email"]),
		AttrName:     strings.TrimSpace(set["security.ldap_attr_name"]),
		AttrLogin:    strings.TrimSpace(set["security.ldap_attr_login"]),
		InsecureTLS:  set["security.ldap_tls_insecure"] == "1",
	}
}

// tryLDAPLogin authenticates against the external directory and maps the
// directory identity to a local user, creating one when configured.
func (s *Server) tryLDAPLogin(ctx context.Context, username, password string) (*model.User, error) {
	set := s.Store.Settings(ctx)
	if set["security.ldap_enabled"] != "1" || strings.TrimSpace(set["security.ldap_url"]) == "" {
		return nil, errors.New("ldap disabled")
	}
	lu, err := ldap.Authenticate(ctx, ldapConfigFromSettings(set), username, password)
	if err != nil {
		return nil, err
	}
	if u, err := s.Store.UserByUsername(ctx, lu.Username); err == nil && u != nil {
		if u.Status != "active" {
			return nil, errors.New("user disabled")
		}
		return u, nil
	}
	if lu.Email != "" {
		if u, err := s.Store.UserByEmail(ctx, lu.Email); err == nil && u != nil {
			if u.Status != "active" {
				return nil, errors.New("user disabled")
			}
			return u, nil
		}
	}
	if set["security.ldap_auto_create"] != "1" {
		return nil, errors.New("ldap user not provisioned")
	}
	role := strings.TrimSpace(set["security.ldap_default_role"])
	if role == "" {
		role = model.RoleAuthor
	}
	uname := sanitizeUsername(lu.Username, username)
	email := lu.Email
	if email == "" {
		email = uname + "@ldap.local"
	}
	randPass := auth.RandomToken(24)
	hash, err := auth.HashPassword(randPass)
	if err != nil {
		return nil, err
	}
	now := store.ParseTime(store.Now())
	display := lu.DisplayName
	if display == "" {
		display = uname
	}
	u := &model.User{
		ID: ids.New(), Username: uname, Email: email, PasswordHash: hash,
		DisplayName: display, Role: role, Status: "active",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.Store.CreateUser(ctx, u); err != nil {
		return nil, err
	}
	return u, nil
}

func sanitizeUsername(preferred, fallback string) string {
	src := strings.TrimSpace(preferred)
	if src == "" {
		src = strings.TrimSpace(fallback)
	}
	var b strings.Builder
	for _, r := range strings.ToLower(src) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-._")
	if out == "" {
		out = "ldapuser"
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

// enforceSecondFactorPolicy blocks password-only logins when the site requires
// second factors to be enrolled.
func (s *Server) enforceSecondFactorPolicy(w http.ResponseWriter, r *http.Request, u *model.User) bool {
	policy := strings.TrimSpace(s.Store.Settings(r.Context())["security.require_2fa"])
	if policy == "" || policy == "off" {
		return true
	}
	required := policy == "all" || ((policy == "admins" || policy == "admin") &&
		(u.Role == model.RoleSuperAdmin || u.Role == model.RoleAdmin))
	if !required {
		return true
	}
	secret, err := s.Store.UserTOTPSecret(r.Context(), u.ID)
	if err == nil && secret != "" && !strings.HasPrefix(secret, "pending:") {
		return true
	}
	writeError(w, http.StatusForbidden, "2fa_required", "当前安全策略要求先启用两步验证（TOTP）后才能登录")
	return false
}
