package render

import (
	"regexp"
	"strings"
)

const (
	beianICPQueryURL       = "https://beian.miit.gov.cn/"
	beianPoliceHomeURL     = "https://beian.mps.gov.cn/"
	beianPoliceQueryURL    = "https://beian.mps.gov.cn/#/query/webSearch?code="
	beianDefaultICPIcon    = "/assets/brand/beian-icp.png"
	beianDefaultPoliceIcon = "/assets/brand/beian-police.png"
)

var beianPoliceDigits = regexp.MustCompile(`[0-9]+`)

// beianICPLink always points at the official MIIT filing query site. The
// filing number itself is still displayed next to the link.
func beianICPLink(icp string) string {
	return beianICPQueryURL
}

// beianPoliceLink derives the official public-security query URL from the
// filing number (for example "京公网安备 11000000000000号"). When no code can be
// found it falls back to the official home page.
func beianPoliceLink(police string) string {
	longest := ""
	for _, digits := range beianPoliceDigits.FindAllString(police, -1) {
		if len(digits) > len(longest) {
			longest = digits
		}
	}
	if longest == "" {
		return beianPoliceHomeURL
	}
	return beianPoliceQueryURL + longest
}

func normalizeBeianIcon(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") ||
		strings.HasPrefix(u, "/") || strings.HasPrefix(u, "data:") {
		return u
	}
	return "/" + u
}

// beianIconOrDefault returns the configured icon, or the bundled official-style
// default icon when no custom icon is configured.
func beianIconOrDefault(raw, fallback string) string {
	if u := normalizeBeianIcon(raw); u != "" {
		return u
	}
	return fallback
}
