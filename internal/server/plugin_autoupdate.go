package server

import (
	"context"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/update"
)

// versionAtLeast reports whether have >= need. "need" may carry a leading
// comparator (">=", ">", "^", "~") which is ignored for the minimum check.
// Epoch ordering comes from update.CompareVersions so legacy 22.x installs
// correctly accept the reset 1.0.0+ version line.
func versionAtLeast(have, need string) bool {
	clean := strings.TrimSpace(need)
	clean = strings.TrimPrefix(clean, ">=")
	clean = strings.TrimPrefix(clean, ">")
	clean = strings.TrimPrefix(clean, "^")
	clean = strings.TrimPrefix(clean, "~")
	clean = strings.TrimSpace(clean)
	return update.CompareVersions(have, clean) >= 0
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// autoUpdateInterval reads plugins.auto_update_hours (1..168, default 6).
func (s *Server) autoUpdateInterval(ctx context.Context) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(s.Store.Settings(ctx)["plugins.auto_update_hours"]))
	if err != nil || n < 1 {
		n = 6
	}
	if n > 168 {
		n = 168
	}
	return time.Duration(n) * time.Hour
}
