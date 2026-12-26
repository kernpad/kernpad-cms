// Package auth implements password hashing, role based access control and
// small token helpers.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"

	"kernpad/internal/model"
)

var ErrInvalidHash = errors.New("invalid password hash")

// HashPassword returns an argon2id hash in the standard PHC string format.
func HashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("密码至少 8 位")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	const (
		timeCost = 3
		memory   = 64 * 1024
		threads  = 2
		keyLen   = 32
	)
	key := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, keyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		memory, timeCost, threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword compares a password against a PHC argon2id hash in constant
// time. Unknown formats fail closed.
func VerifyPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var memory uint32
	var timeCost uint32
	var threads uint8
	for _, kv := range strings.Split(parts[3], ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return false
		}
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return false
		}
		switch k {
		case "m":
			memory = uint32(n)
		case "t":
			timeCost = uint32(n)
		case "p":
			threads = uint8(n)
		}
	}
	if memory == 0 || timeCost == 0 || threads == 0 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// RandomToken returns a URL safe random string of n bytes of entropy.
func RandomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Permission names used across handlers.
const (
	PermContentCreate    = "content:create"
	PermContentUpdateOwn = "content:update:own"
	PermContentUpdateAny = "content:update:any"
	PermContentPublish   = "content:publish"
	PermContentApprove   = "content:approve"
	PermContentSubmit    = "content:submit"
	PermContentDelete    = "content:delete"
	PermContentPurge     = "content:purge"
	PermContentDraft     = "content:read:draft"
	PermUserManage       = "user:manage"
	PermSettingsWrite    = "settings:write"
	PermThemeManage      = "theme:manage"
	PermPluginInstall    = "plugin:install"
	PermPluginManage     = "plugin:manage"
	PermAuditRead        = "audit:read"
	PermMediaManage      = "media:manage"
	PermBackupRun        = "backup:run"
	PermCommentModerate  = "comment:moderate"
	PermTaxonomyManage   = "taxonomy:manage"
	PermSystemSuper      = "system:super"
	PermStatsRead        = "stats:read"
)

var rolePerms = map[string]map[string]bool{
	model.RoleSuperAdmin: allPerms(),
	model.RoleAdmin:      without(allPerms(), PermSystemSuper),
	model.RoleEditor: set(
		PermContentCreate, PermContentUpdateOwn, PermContentUpdateAny, PermContentPublish, PermContentApprove, PermContentSubmit,
		PermContentDelete, PermContentDraft, PermMediaManage, PermTaxonomyManage, PermCommentModerate, PermStatsRead,
	),
	model.RoleAuthor: set(
		PermContentCreate, PermContentUpdateOwn, PermContentDraft, PermContentSubmit, PermMediaManage,
	),
	model.RoleContrib: set(
		PermContentCreate, PermContentUpdateOwn, PermContentDraft, PermContentSubmit,
	),
	model.RoleSubscriber: set(),
}

func set(perms ...string) map[string]bool {
	m := make(map[string]bool, len(perms))
	for _, p := range perms {
		m[p] = true
	}
	return m
}

func allPerms() map[string]bool {
	return set(
		PermContentCreate, PermContentUpdateOwn, PermContentUpdateAny, PermContentPublish,
		PermContentApprove, PermContentSubmit, PermContentDelete, PermContentPurge, PermContentDraft, PermUserManage, PermSettingsWrite,
		PermThemeManage, PermPluginInstall, PermPluginManage, PermAuditRead, PermMediaManage,
		PermBackupRun, PermCommentModerate, PermTaxonomyManage, PermSystemSuper, PermStatsRead,
	)
}

func without(m map[string]bool, keys ...string) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

// Can reports whether the role holds a permission.
func Can(role, perm string) bool {
	if role == model.RoleSuperAdmin {
		return true
	}
	overrideMu.RLock()
	if m, ok := overrides[role]; ok {
		v := m[perm]
		overrideMu.RUnlock()
		return v
	}
	overrideMu.RUnlock()
	return rolePerms[role][perm]
}

// CanEditContent combines the generic update permission with the per-content
// ownership rule.
func CanEditContent(u *model.User, authorID string) bool {
	if u == nil {
		return false
	}
	if Can(u.Role, PermContentUpdateAny) {
		return true
	}
	return Can(u.Role, PermContentUpdateOwn) && u.ID == authorID
}

// ValidRole reports whether role is one of the known roles.
func ValidRole(role string) bool {
	if _, ok := rolePerms[role]; ok {
		return true
	}
	_, ok := CustomRoleByID(role)
	return ok
}

// RoleLabel returns the Chinese label shown in the admin.
func RoleLabel(role string) string {
	switch role {
	case model.RoleSuperAdmin:
		return "超级管理员"
	case model.RoleAdmin:
		return "管理员"
	case model.RoleEditor:
		return "编辑"
	case model.RoleAuthor:
		return "作者"
	case model.RoleContrib:
		return "投稿者"
	case model.RoleSubscriber:
		return "订阅者"
	default:
		if cr, ok := CustomRoleByID(role); ok && cr.Name != "" {
			return cr.Name
		}
		return role
	}
}
