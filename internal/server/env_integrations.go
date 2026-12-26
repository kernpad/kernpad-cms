package server

import (
	"context"
	"os"
	"strings"

	"kernpad/internal/storage"
)

// applyIntegrationEnv lets container deployments (Docker Compose / Kubernetes)
// configure shared cache and Meilisearch from container environment variables
// without a first boot trip through the admin UI. Explicit env wins over the
// stored settings; unset env keeps whatever the admin UI saved.
func (s *Server) applyIntegrationEnv(ctx context.Context) {
	if s == nil || s.Store == nil {
		return
	}
	kv := map[string]string{}
	if addr := strings.TrimSpace(os.Getenv("KERNPAD_REDIS_ADDR")); addr != "" {
		kv["cache.shared"] = "1"
		kv["cache.backend"] = "redis"
		kv["cache.redis_addr"] = addr
		if pwd := os.Getenv("KERNPAD_REDIS_PASSWORD"); pwd != "" {
			kv["cache.redis_password"] = pwd
		}
		if db := strings.TrimSpace(os.Getenv("KERNPAD_REDIS_DB")); db != "" {
			kv["cache.redis_db"] = db
		}
	}
	if host := strings.TrimSpace(os.Getenv("KERNPAD_MEILI_HOST")); host != "" {
		kv["search.meili_host"] = host
		kv["search.meili_auto"] = "1"
		if key := os.Getenv("KERNPAD_MEILI_KEY"); key != "" {
			kv["search.meili_key"] = key
		}
		if idx := strings.TrimSpace(os.Getenv("KERNPAD_MEILI_INDEX")); idx != "" {
			kv["search.meili_index"] = idx
		}
	}
	// Object storage (S3/MinIO). Explicit env wins over admin settings, same as
	// Redis/Meilisearch. This let container HA stacks attach a shared bucket
	// without a first-boot UI trip.
	storageEnv := map[string]string{
		"KERNPAD_STORAGE_DRIVER":            "storage.driver",
		"KERNPAD_STORAGE_ENDPOINT":          "storage.endpoint",
		"KERNPAD_STORAGE_INTERNAL_ENDPOINT": "storage.internal_endpoint",
		"KERNPAD_STORAGE_REGION":            "storage.region",
		"KERNPAD_STORAGE_BUCKET":            "storage.bucket",
		"KERNPAD_STORAGE_ACCESS_KEY":        "storage.access_key",
		"KERNPAD_STORAGE_SECRET_KEY":        "storage.secret_key",
		"KERNPAD_STORAGE_PUBLIC_BASE":       "storage.public_base",
		"KERNPAD_STORAGE_PATH_PREFIX":       "storage.path_prefix",
		"KERNPAD_STORAGE_FORCE_PATH_STYLE":  "storage.force_path_style",
		"KERNPAD_STORAGE_PRIVATE":           "storage.private",
	}
	for envName, settingKey := range storageEnv {
		v := strings.TrimSpace(os.Getenv(envName))
		if v == "" {
			continue
		}
		switch envName {
		case "KERNPAD_STORAGE_FORCE_PATH_STYLE", "KERNPAD_STORAGE_PRIVATE":
			if v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes") {
				v = "1"
			} else if v == "0" || strings.EqualFold(v, "false") || strings.EqualFold(v, "no") {
				v = "0"
			}
		}
		kv[settingKey] = v
	}
	if len(kv) == 0 {
		return
	}
	if err := s.Store.SetSettings(ctx, kv); err != nil && s.Logger != nil {
		s.Logger.Warn("apply integration env settings failed", "err", err)
	}
	if cfg := storage.FromSettings(s.Store.Settings(ctx)); cfg.Enabled() && cfg.Ready() {
		s.Store.MediaBaseURL = cfg.BaseURL()
	}
}
