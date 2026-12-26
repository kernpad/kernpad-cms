package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/model"
	"kernpad/internal/redisproto"
)

// redisConfigFromSettings builds the RESP client config from site settings.
func redisConfigFromSettings(set map[string]string) redisproto.Config {
	addr := strings.TrimSpace(set["cache.redis_addr"])
	db, _ := strconv.Atoi(strings.TrimSpace(set["cache.redis_db"]))
	prefix := strings.TrimSpace(set["cache.redis_prefix"])
	if prefix == "" {
		prefix = "kernpad"
	}
	mode := strings.TrimSpace(set["cache.redis_mode"])
	if mode == "" {
		mode = "single"
	}
	var sentinels []string
	for _, p := range strings.Split(set["cache.redis_sentinels"], ",") {
		if p = strings.TrimSpace(p); p != "" {
			sentinels = append(sentinels, p)
		}
	}
	return redisproto.Config{
		Addr:          addr,
		Password:      set["cache.redis_password"],
		DB:            db,
		TLS:           set["cache.redis_tls"] == "1",
		Prefix:        prefix,
		Timeout:       2 * time.Second,
		Mode:          mode,
		MasterName:    strings.TrimSpace(set["cache.redis_master_name"]),
		SentinelAddrs: sentinels,
	}
}

func redisSig(c redisproto.Config) string {
	return c.Mode + "|" + c.Addr + "|" + c.MasterName + "|" + strings.Join(c.SentinelAddrs, ",") + "|" +
		c.Password + "|" + strconv.Itoa(c.DB) + "|" + strconv.FormatBool(c.TLS) + "|" + c.Prefix
}

// redisClient lazily connects to Redis when cache.backend or session.backend is
// set to redis and a broker address is configured. Redis is optional: errors
// are returned and callers fall back to memory/database behaviour.
func (s *Server) redisClient(ctx context.Context) (*redisproto.Client, error) {
	if s.Store == nil {
		return nil, errors.New("store not ready")
	}
	set := s.Store.Settings(ctx)
	useRedis := set["cache.backend"] == "redis" || set["session.backend"] == "redis"
	if !useRedis {
		return nil, errors.New("redis backend disabled")
	}
	cfg := redisConfigFromSettings(set)
	if cfg.Addr == "" && !(cfg.Mode == "sentinel" && cfg.MasterName != "" && len(cfg.SentinelAddrs) > 0) {
		return nil, errors.New("redis address not configured")
	}
	sig := redisSig(cfg)
	s.redisMu.Lock()
	defer s.redisMu.Unlock()
	if s.redisClientConn != nil && s.redisSig == sig {
		return s.redisClientConn, nil
	}
	if s.redisClientConn != nil {
		_ = s.redisClientConn.Close()
		s.redisClientConn = nil
		s.redisSig = ""
	}
	cl, err := redisproto.New(cfg)
	if err != nil {
		return nil, err
	}
	s.redisClientConn = cl
	s.redisSig = sig
	return cl, nil
}

func (s *Server) redisClose() {
	s.redisMu.Lock()
	if s.redisClientConn != nil {
		_ = s.redisClientConn.Close()
		s.redisClientConn = nil
		s.redisSig = ""
	}
	s.redisMu.Unlock()
}

func cacheBackendName(ctx context.Context, s *Server) string {
	if s == nil || s.Store == nil {
		return "memory"
	}
	set := s.Store.Settings(ctx)
	if set["cache.shared"] != "1" {
		return "memory"
	}
	cfg := redisConfigFromSettings(set)
	if set["cache.backend"] == "redis" && redisConfigured(cfg) {
		return "redis"
	}
	if set["cache.backend"] == "db" {
		return "db"
	}
	return "db"
}

type redisPageEntry struct {
	Headers map[string][]string `json:"h"`
	Body    []byte              `json:"b"`
	Expires int64               `json:"e"`
}

func redisPageKey(epoch int64, key string) string {
	return "page:" + strconv.FormatInt(epoch, 10) + ":" + key
}

func (s *Server) redisPageGet(ctx context.Context, key string, epoch int64) (*cachedPage, bool) {
	cl, err := s.redisClient(ctx)
	if err != nil {
		return nil, false
	}
	raw, ok, err := cl.Get(redisPageKey(epoch, key))
	if err != nil || !ok {
		return nil, false
	}
	var ent redisPageEntry
	if err := json.Unmarshal([]byte(raw), &ent); err != nil {
		return nil, false
	}
	if ent.Expires > 0 && time.Now().Unix() > ent.Expires {
		return nil, false
	}
	return &cachedPage{body: ent.Body, headers: http.Header(ent.Headers), expires: time.Unix(ent.Expires, 0)}, true
}

func (s *Server) redisPagePut(ctx context.Context, key string, epoch int64, body []byte, hdr map[string][]string, ttl time.Duration) {
	cl, err := s.redisClient(ctx)
	if err != nil {
		return
	}
	ent := redisPageEntry{Headers: hdr, Body: body, Expires: time.Now().Add(ttl).Unix()}
	raw, err := json.Marshal(ent)
	if err != nil {
		return
	}
	if err := cl.Set(redisPageKey(epoch, key), string(raw), ttl); err != nil && s.Logger != nil {
		s.Logger.Debug("redis page cache put failed", "err", err)
	}
}

// --- optional Redis session cache (short TTL to bound revocation delay) ---

func sessionCacheKey(token string) string {
	return "sess:" + tokenHash(token)
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:16])
}

type redisSessionEntry struct {
	Session model.Session `json:"s"`
	User    model.User    `json:"u"`
}

func (s *Server) redisSessionEnabled(ctx context.Context) bool {
	if s.Store == nil {
		return false
	}
	set := s.Store.Settings(ctx)
	return set["session.backend"] == "redis" && redisConfigured(redisConfigFromSettings(set))
}

func redisConfigured(cfg redisproto.Config) bool {
	if cfg.Mode == "sentinel" {
		return cfg.MasterName != "" && len(cfg.SentinelAddrs) > 0
	}
	return strings.TrimSpace(cfg.Addr) != ""
}

func (s *Server) redisSessionGet(ctx context.Context, token string) (*model.Session, *model.User, bool) {
	cl, err := s.redisClient(ctx)
	if err != nil {
		return nil, nil, false
	}
	raw, ok, err := cl.Get(sessionCacheKey(token))
	if err != nil || !ok {
		return nil, nil, false
	}
	var ent redisSessionEntry
	if err := json.Unmarshal([]byte(raw), &ent); err != nil {
		return nil, nil, false
	}
	if ent.User.ID == "" || ent.User.Status != "active" {
		return nil, nil, false
	}
	if !ent.Session.ExpiresAt.IsZero() && time.Now().After(ent.Session.ExpiresAt) {
		return nil, nil, false
	}
	u := ent.User
	sess := ent.Session
	return &sess, &u, true
}

func (s *Server) redisSessionPut(ctx context.Context, token string, sess *model.Session, u *model.User) {
	if sess == nil || u == nil {
		return
	}
	ttl := time.Until(sess.ExpiresAt)
	if ttl <= 0 {
		return
	}
	if ttl > 60*time.Second {
		ttl = 60 * time.Second
	}
	cl, err := s.redisClient(ctx)
	if err != nil {
		return
	}
	raw, err := json.Marshal(redisSessionEntry{Session: *sess, User: *u})
	if err != nil {
		return
	}
	if err := cl.Set(sessionCacheKey(token), string(raw), ttl); err != nil && s.Logger != nil {
		s.Logger.Debug("redis session cache put failed", "err", err)
	}
}

func (s *Server) redisSessionDelete(ctx context.Context, token string) {
	if strings.TrimSpace(token) == "" {
		return
	}
	cl, err := s.redisClient(ctx)
	if err != nil {
		return
	}
	_ = cl.Del(sessionCacheKey(token))
}

// --- admin status endpoints for optional Redis ---

func (s *Server) redisStatus(ctx context.Context) map[string]any {
	set := s.Store.Settings(ctx)
	cfg := redisConfigFromSettings(set)
	out := map[string]any{
		"cache_backend":   cacheBackendName(ctx, s),
		"session_backend": set["session.backend"],
		"configured":      cfg.Addr != "" || (cfg.Mode == "sentinel" && cfg.MasterName != "" && len(cfg.SentinelAddrs) > 0),
		"addr":            cfg.Addr,
		"mode":            cfg.Mode,
		"master_name":     cfg.MasterName,
		"sentinels":       len(cfg.SentinelAddrs),
	}
	cl, err := s.redisClient(ctx)
	if err != nil {
		out["connected"] = false
		out["error"] = err.Error()
		return out
	}
	if err := cl.Ping(); err != nil {
		out["connected"] = false
		out["error"] = err.Error()
		return out
	}
	out["connected"] = true
	return out
}
