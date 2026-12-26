package update

import (
	"net"
	"strings"
)

// ResolveChannelURL expands "{channel}" in the configured manifest URL.
// Without the placeholder the URL is returned unchanged, so existing setups
// keep working.
func ResolveChannelURL(template, channel string) string {
	template = strings.TrimSpace(template)
	if channel == "" {
		channel = "stable"
	}
	return strings.ReplaceAll(template, "{channel}", channel)
}

// NormalizeChannel maps user input to stable|beta.
func NormalizeChannel(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "beta", "preview", "insider":
		return "beta"
	default:
		return "stable"
	}
}

// HealthURL turns a listen address (":8080", "0.0.0.0:8080",
// "127.0.0.1:8080") into a loopback health URL for the watchdog script.
func HealthURL(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		addr = ":8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		// Maybe a bare port such as "8080".
		if strings.HasPrefix(addr, ":") {
			port = strings.TrimPrefix(addr, ":")
		} else {
			port = addr
		}
		host = ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "8080"
	}
	return "http://" + host + ":" + port + "/healthz"
}
