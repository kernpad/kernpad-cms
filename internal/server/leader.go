package server

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"kernpad/internal/ids"
	"kernpad/internal/leader"
)

type leaderRuntime struct {
	mu       sync.Mutex
	election *leader.Election
	active   bool
	backend  string
	key      string
	instance string
	last     string
	lastErr  string
	sig      string
}

func (s *Server) leaderConfig(ctx context.Context) leader.Config {
	st := s.Store.Settings(ctx)
	ttl := 15
	if n, err := strconv.Atoi(strings.TrimSpace(st["leader.ttl_seconds"])); err == nil && n >= 5 && n <= 300 {
		ttl = n
	}
	return leader.Config{
		Backend: strings.ToLower(strings.TrimSpace(st["leader.backend"])),
		URL:     strings.TrimSpace(st["leader.url"]),
		Token:   strings.TrimSpace(st["leader.token"]),
		Key:     strings.TrimSpace(st["leader.key"]),
		TTL:     time.Duration(ttl) * time.Second,
	}
}

func (s *Server) leaderRuntime() *leaderRuntime {
	if s.leaderRun == nil {
		s.leaderRun = &leaderRuntime{instance: ids.New()}
	}
	return s.leaderRun
}

// runLeaderElection campaigns for the global worker lease when an external
// backend (Consul or etcd) is configured. Without one, every node keeps using
// the database-level per-worker locks and is treated as eligible.
func (s *Server) runLeaderElection(ctx context.Context) {
	rt := s.leaderRuntime()
	tick := 3 * time.Second
	for {
		cfg := s.leaderConfig(ctx)
		sig := cfg.Backend + "|" + cfg.URL + "|" + cfg.Key + "|" + cfg.Token + "|" + cfg.TTL.String()
		rt.mu.Lock()
		changed := rt.sig != sig
		if changed {
			if rt.election != nil {
				_ = rt.election.Release(context.Background())
			}
			rt.sig = sig
			rt.active = false
			rt.election = nil
			rt.backend = cfg.Backend
			rt.key = cfg.Key
			rt.last = time.Now().UTC().Format(time.RFC3339)
			rt.lastErr = ""
			if cfg.Backend != "" && cfg.URL != "" {
				rt.election = leader.New(cfg)
				rt.instance = rt.election.InstanceID()
			}
		}
		e := rt.election
		active := rt.active
		backend := rt.backend
		rt.mu.Unlock()

		if cfg.Backend == "" {
			rt.mu.Lock()
			rt.active = false
			rt.last = time.Now().UTC().Format(time.RFC3339)
			rt.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}
		if e == nil {
			rt.mu.Lock()
			rt.last = time.Now().UTC().Format(time.RFC3339)
			rt.lastErr = "leader backend is not configured (missing url)"
			rt.mu.Unlock()
		} else {
			cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			if active {
				err := e.Renew(cctx)
				cancel()
				rt.mu.Lock()
				rt.last = time.Now().UTC().Format(time.RFC3339)
				if err != nil {
					rt.active = false
					rt.lastErr = err.Error()
					_ = e.Release(context.Background())
				} else {
					rt.lastErr = ""
				}
				rt.mu.Unlock()
			} else {
				ok, err := e.Acquire(cctx)
				cancel()
				rt.mu.Lock()
				rt.last = time.Now().UTC().Format(time.RFC3339)
				if err != nil {
					rt.active = false
					rt.lastErr = err.Error()
				} else {
					rt.active = ok
					rt.lastErr = ""
					if ok && s.Logger != nil {
						s.Logger.Info("leader elected", "backend", backend, "key", cfg.Key, "instance", cfg.InstanceID)
					}
				}
				rt.mu.Unlock()
			}
		}
		ttl := cfg.TTL
		if ttl < 5*time.Second {
			ttl = 15 * time.Second
		}
		wait := ttl / 3
		if wait < 2*time.Second {
			wait = 2 * time.Second
		}
		if wait > 15*time.Second {
			wait = 15 * time.Second
		}
		if wait < tick {
			wait = tick
		}
		select {
		case <-ctx.Done():
			rt.mu.Lock()
			if rt.election != nil {
				_ = rt.election.Release(context.Background())
			}
			rt.active = false
			rt.mu.Unlock()
			return
		case <-time.After(wait):
		}
	}
}

func (s *Server) leaderAllowed(ctx context.Context) bool {
	st := s.Store.Settings(ctx)
	if strings.TrimSpace(st["leader.backend"]) == "" {
		return true
	}
	rt := s.leaderRuntime()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.active
}

func (s *Server) leaderStatus(ctx context.Context) map[string]any {
	st := s.Store.Settings(ctx)
	rt := s.leaderRuntime()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	backend := strings.TrimSpace(st["leader.backend"])
	active := true
	status := "database-lock"
	if backend != "" {
		active = rt.active
		status = "follower"
		if active {
			status = "leader"
		}
	}
	return map[string]any{
		"backend":       backend,
		"url":           strings.TrimSpace(st["leader.url"]),
		"key":           strings.TrimSpace(st["leader.key"]),
		"ttl_seconds":   strings.TrimSpace(st["leader.ttl_seconds"]),
		"status":        status,
		"active":        active,
		"instance":      rt.instance,
		"last_check_at": rt.last,
		"last_error":    rt.lastErr,
	}
}

func (s *Server) apiLeaderStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.leaderStatus(r.Context()))
}

// workerLabel is used in logs for clarity.
func leaderSummary(ctx context.Context, s *Server) string {
	st := s.Store.Settings(ctx)
	b := strings.TrimSpace(st["leader.backend"])
	if b == "" {
		return "database-locks"
	}
	return fmt.Sprintf("%s:%v", b, s.leaderAllowed(ctx))
}
