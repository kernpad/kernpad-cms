package plugin

import (
	"context"
	"fmt"
	"strings"
)

// CheckRequires validates a manifest's requires expression against the running
// app version and installed plugins.
//
// Expression syntax (comma separated):
//
//	kernpad>=1.0.0
//	plugin:hello-badge>=1.0.0
func (m *Manager) checkRequires(ctx context.Context, mf Manifest) error {
	req := strings.TrimSpace(mf.Requires)
	if req == "" {
		return nil
	}
	for _, part := range strings.Split(req, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, "kernpad") {
			op, ver := splitConstraint(strings.TrimSpace(strings.TrimPrefix(part, "kernpad")))
			if op == "" {
				return fmt.Errorf("requires 语法错误：%s", part)
			}
			if !m.versionSatisfies(m.appVersion, op, ver) {
				return fmt.Errorf("需要 Kernpad %s%s，当前 %s", op, ver, m.appVersion)
			}
			continue
		}
		if strings.HasPrefix(part, "plugin:") {
			rest := strings.TrimPrefix(part, "plugin:")
			id, op, ver := splitPluginConstraint(rest)
			if id == "" || op == "" {
				return fmt.Errorf("requires 语法错误：%s", part)
			}
			p, err := m.store.PluginByID(ctx, id)
			if err != nil {
				return fmt.Errorf("依赖插件 %s 未安装", id)
			}
			if !p.Enabled {
				return fmt.Errorf("依赖插件 %s 未启用", id)
			}
			if !m.versionSatisfies(p.Version, op, ver) {
				return fmt.Errorf("依赖插件 %s 需要 %s%s，当前 %s", id, op, ver, p.Version)
			}
			continue
		}
		return fmt.Errorf("未知依赖：%s", part)
	}
	return nil
}

func splitConstraint(s string) (op, ver string) {
	for _, o := range []string{">=", "<=", "==", ">", "<"} {
		if strings.HasPrefix(s, o) {
			return o, strings.TrimSpace(strings.TrimPrefix(s, o))
		}
	}
	return "", ""
}

func splitPluginConstraint(s string) (id, op, ver string) {
	for _, o := range []string{">=", "<=", "==", ">", "<"} {
		if i := strings.Index(s, o); i > 0 {
			return strings.TrimSpace(s[:i]), o, strings.TrimSpace(s[i+len(o):])
		}
	}
	return "", "", ""
}

func (m *Manager) versionSatisfies(current, op, want string) bool {
	c := compareVersions(current, want)
	switch op {
	case ">=":
		return c >= 0
	case ">":
		return c > 0
	case "<=":
		return c <= 0
	case "<":
		return c < 0
	case "==":
		return c == 0
	}
	return false
}

// SetAppVersion records the running Kernpad version for requires checks.
func (m *Manager) SetAppVersion(v string) {
	m.appVersion = strings.TrimPrefix(strings.TrimSpace(v), "v")
}
