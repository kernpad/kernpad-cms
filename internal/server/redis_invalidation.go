package server

import (
	"context"
	"strconv"
	"time"
)

// redisPublishInvalidation notifies other Kernpad instances that the shared
// page/session cache epoch changed and their local caches must be dropped.
// Delivery is best-effort: nodes still converge via the periodic epoch sync.
func (s *Server) redisPublishInvalidation(ctx context.Context, epoch int64) {
	if s == nil || s.Store == nil {
		return
	}
	set := s.Store.Settings(ctx)
	if set["cache.shared"] != "1" || set["cache.backend"] != "redis" || !redisConfigured(redisConfigFromSettings(set)) {
		return
	}
	cl, err := s.redisClient(ctx)
	if err != nil {
		return
	}
	if err := cl.Publish("invalidate", strconv.FormatInt(epoch, 10)); err != nil && s.Logger != nil {
		s.Logger.Debug("redis invalidation publish failed", "err", err)
	}
}

// runRedisInvalidation subscribes to the shared invalidation channel and drops
// this instance's in-process cache when another node writes content/settings.
func (s *Server) runRedisInvalidation(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		set := s.Store.Settings(ctx)
		cfg := redisConfigFromSettings(set)
		if set["cache.shared"] != "1" || set["cache.backend"] != "redis" || !redisConfigured(cfg) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
			}
			continue
		}
		cl, err := s.redisClient(ctx)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		_ = cl.Subscribe(ctx, "invalidate", func(msg string) {
			if ep, err := strconv.ParseInt(msg, 10, 64); err == nil && s.pageCache != nil {
				s.pageCache.mu.Lock()
				if ep > s.pageCache.epoch || s.pageCache.epoch == 0 {
					s.pageCache.epoch = ep
					s.pageCache.items = map[string]*cachedPage{}
				}
				s.pageCache.epochAt = time.Now()
				s.pageCache.mu.Unlock()
			} else if s.pageCache != nil {
				s.pageCache.purge()
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}
