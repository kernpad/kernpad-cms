package auth

import (
	"encoding/json"
	"sync"

	"kernpad/internal/model"
)

var (
	overrideMu sync.RWMutex
	overrides  map[string]map[string]bool
)

// SetOverrides replaces the custom role matrix from settings. Unknown roles or
// permissions are ignored; super_admin always keeps every permission.
func SetOverrides(raw string) error {
	if raw == "" {
		overrideMu.Lock()
		overrides = nil
		overrideMu.Unlock()
		return nil
	}
	var parsed map[string][]string
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return err
	}
	valid := allPerms()
	next := map[string]map[string]bool{}
	for role, perms := range parsed {
		if role == model.RoleSuperAdmin {
			continue
		}
		m := map[string]bool{}
		for _, p := range perms {
			if valid[p] {
				m[p] = true
			}
		}
		next[role] = m
	}
	overrideMu.Lock()
	overrides = next
	overrideMu.Unlock()
	return nil
}

// Matrix returns the effective permission matrix for the admin UI.
func Matrix() map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, role := range Roles() {
		m := map[string]bool{}
		for _, p := range AllPermissions() {
			m[p] = Can(role, p)
		}
		out[role] = m
	}
	return out
}

// Roles lists the built-in roles in display order.
func Roles() []string {
	base := []string{
		model.RoleSuperAdmin,
		model.RoleAdmin,
		model.RoleEditor,
		model.RoleAuthor,
		model.RoleContrib,
		model.RoleSubscriber,
	}
	customMu.RLock()
	defer customMu.RUnlock()
	for _, r := range customRoles {
		base = append(base, r.ID)
	}
	return base
}

// AllPermissions lists every permission key.
func AllPermissions() []string {
	valid := allPerms()
	out := make([]string, 0, len(valid))
	for p := range valid {
		out = append(out, p)
	}
	return out
}
