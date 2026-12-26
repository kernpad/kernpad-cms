package auth

import (
	"encoding/json"
	"sync"

	"kernpad/internal/model"
)

// CustomRole is a user-defined role stored in settings (auth.custom_roles).
// Permissions for every role (built-in overrides and custom roles alike) live
// in auth.role_perms and are loaded through SetOverrides.
type CustomRole struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

var (
	customMu    sync.RWMutex
	customRoles []CustomRole
)

// SetCustomRoles loads the JSON list of custom roles. Unknown or duplicate ids
// and ids colliding with built-in roles are ignored.
func SetCustomRoles(raw string) error {
	if raw == "" {
		customMu.Lock()
		customRoles = nil
		customMu.Unlock()
		return nil
	}
	var list []CustomRole
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return err
	}
	seen := map[string]bool{}
	out := make([]CustomRole, 0, len(list))
	for _, r := range list {
		if r.ID == "" || seen[r.ID] {
			continue
		}
		if _, builtIn := rolePerms[r.ID]; builtIn || r.ID == model.RoleSuperAdmin {
			continue
		}
		r.Name = sanitizeRoleName(r.Name, r.ID)
		seen[r.ID] = true
		out = append(out, r)
	}
	customMu.Lock()
	customRoles = out
	customMu.Unlock()
	return nil
}

func sanitizeRoleName(name, fallback string) string {
	if name == "" {
		return fallback
	}
	if len(name) > 60 {
		name = name[:60]
	}
	return name
}

// CustomRoles returns a copy of the custom role definitions.
func CustomRoles() []CustomRole {
	customMu.RLock()
	defer customMu.RUnlock()
	out := make([]CustomRole, len(customRoles))
	copy(out, customRoles)
	return out
}

// CustomRoleByID returns a custom role definition when present.
func CustomRoleByID(id string) (CustomRole, bool) {
	customMu.RLock()
	defer customMu.RUnlock()
	for _, r := range customRoles {
		if r.ID == id {
			return r, true
		}
	}
	return CustomRole{}, false
}

// IsCustomRole reports whether id is a user-defined role.
func IsCustomRole(id string) bool {
	_, ok := CustomRoleByID(id)
	return ok
}

// ParseCustomRoles decodes a raw JSON value.
func ParseCustomRoles(raw string) ([]CustomRole, error) {
	var list []CustomRole
	if raw == "" {
		return nil, nil
	}
	err := json.Unmarshal([]byte(raw), &list)
	return list, err
}

// MarshalCustomRoles encodes custom roles for settings storage.
func MarshalCustomRoles(list []CustomRole) (string, error) {
	if list == nil {
		list = []CustomRole{}
	}
	b, err := json.Marshal(list)
	return string(b), err
}
