package server

import (
	"context"
	"fmt"
	"os"
	"time"
)

func (s *Server) lockOwner() string {
	host, _ := os.Hostname()
	return fmt.Sprintf("%s:%d", host, os.Getpid())
}

// runWithLock runs fn only if this instance owns the named lease. It is the
// multi-instance guard for periodic housekeeping jobs.
func (s *Server) runWithLock(ctx context.Context, name string, ttl time.Duration, fn func(context.Context)) {
	if !s.leaderAllowed(ctx) {
		return
	}
	owner := s.lockOwner()
	ok, err := s.Store.AcquireLock(ctx, name, owner, ttl)
	if err != nil || !ok {
		return
	}
	defer s.Store.ReleaseLock(context.Background(), name, owner)
	fn(ctx)
}
