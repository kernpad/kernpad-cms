// Package config loads Kernpad configuration from a TOML file and environment
// variables. Environment variables win over the file, flags win over both.
package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Addr    string `toml:"addr"`
	BaseURL string `toml:"base_url"`
	DataDir string `toml:"data_dir"`
	DBPath  string `toml:"db_path"`
	// DBDriver selects the storage backend: sqlite (default), mysql or postgres.
	DBDriver string `toml:"db_driver"`
	// DSN is the connection string for mysql/postgres. It may contain
	// credentials, so prefer KERNPAD_DSN over the config file.
	DSN       string `toml:"dsn"`
	MediaDir  string `toml:"media_dir"`
	ThemeDir  string `toml:"theme_dir"`
	PluginDir string `toml:"plugin_dir"`
	BackupDir string `toml:"backup_dir"`
	Env       string `toml:"env"`
	Secret    string `toml:"secret"`
	// CookieSecure forces the session cookie Secure flag when the detected
	// scheme is http (useful behind a TLS terminator).
	CookieSecure bool `toml:"cookie_secure"`
	// AutoSetup is true when the installer has not been completed yet; it only
	// affects which message the front page shows.
	LogLevel string `toml:"log_level"`
	// LogFile enables size based rotation of the structured log. Empty keeps
	// logs on stdout only.
	LogFile  string `toml:"log_file"`
	LogMaxMB int    `toml:"log_max_mb"`
	LogKeep  int    `toml:"log_keep"`
	// ACMEDomain enables automatic HTTPS through Let's Encrypt (HTTP-01 on
	// :80 plus TLS on Addr). Leave empty to serve plain HTTP (put a reverse
	// proxy in front for TLS).
	ACMEDomain string `toml:"acme_domain"`
	ACMEEmail  string `toml:"acme_email"`
}

func Default() Config {
	return Config{
		Addr:      ":8080",
		Env:       "production",
		LogLevel:  "info",
		DataDir:   "data",
		DBPath:    "",
		MediaDir:  "",
		ThemeDir:  "themes",
		PluginDir: "",
		BackupDir: "",
	}
}

// Load merges defaults, the optional TOML file and KERNPAD_* environment
// variables. The file may be absent.
func Load(path string) Config {
	c := Default()
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			parseTOML(raw, &c)
		}
	}
	env := func(k string, dst *string) {
		if v := os.Getenv(k); v != "" {
			*dst = v
		}
	}
	env("KERNPAD_ADDR", &c.Addr)
	env("KERNPAD_BASE_URL", &c.BaseURL)
	env("KERNPAD_DATA_DIR", &c.DataDir)
	env("KERNPAD_DB", &c.DBPath)
	env("KERNPAD_DB_DRIVER", &c.DBDriver)
	env("KERNPAD_DSN", &c.DSN)
	env("KERNPAD_MEDIA_DIR", &c.MediaDir)
	env("KERNPAD_THEME_DIR", &c.ThemeDir)
	env("KERNPAD_PLUGIN_DIR", &c.PluginDir)
	env("KERNPAD_BACKUP_DIR", &c.BackupDir)
	env("KERNPAD_ENV", &c.Env)
	env("KERNPAD_SECRET", &c.Secret)
	env("KERNPAD_LOG_LEVEL", &c.LogLevel)
	env("KERNPAD_LOG_FILE", &c.LogFile)
	env("KERNPAD_ACME_DOMAIN", &c.ACMEDomain)
	env("KERNPAD_ACME_EMAIL", &c.ACMEEmail)
	if v := os.Getenv("KERNPAD_LOG_MAX_MB"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.LogMaxMB = n
		}
	}
	if v := os.Getenv("KERNPAD_LOG_KEEP"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.LogKeep = n
		}
	}
	if v := os.Getenv("KERNPAD_COOKIE_SECURE"); v != "" {
		c.CookieSecure = v == "1" || strings.EqualFold(v, "true")
	}
	if c.DBPath == "" {
		c.DBPath = filepath.Join(c.DataDir, "kernpad.db")
	}
	if c.MediaDir == "" {
		c.MediaDir = filepath.Join(c.DataDir, "media")
	}
	if c.PluginDir == "" {
		c.PluginDir = filepath.Join(c.DataDir, "plugins")
	}
	if c.BackupDir == "" {
		c.BackupDir = filepath.Join(c.DataDir, "backups")
	}
	return c
}

// parseTOML understands the flat key/value TOML subset Kernpad documents.
// It intentionally avoids a third-party dependency: one `key = value` per
// line, `#` comments, quoted or bare strings, booleans and integers.
func parseTOML(raw []byte, c *Config) {
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		v = strings.Trim(v, `"'`)
		switch k {
		case "addr":
			c.Addr = v
		case "base_url":
			c.BaseURL = v
		case "data_dir":
			c.DataDir = v
		case "db_path":
			c.DBPath = v
		case "db_driver":
			c.DBDriver = v
		case "dsn":
			c.DSN = v
		case "media_dir":
			c.MediaDir = v
		case "theme_dir":
			c.ThemeDir = v
		case "plugin_dir":
			c.PluginDir = v
		case "backup_dir":
			c.BackupDir = v
		case "env":
			c.Env = v
		case "secret":
			c.Secret = v
		case "log_level":
			c.LogLevel = v
		case "cookie_secure":
			b, err := strconv.ParseBool(v)
			if err == nil {
				c.CookieSecure = b
			}
		}
	}
}
