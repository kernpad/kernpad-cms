package server

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/model"
)

// mediaDailyQuota returns the configured per-account daily upload quota in
// bytes (0 disables the check).
func (s *Server) mediaDailyQuota(ctx context.Context) int64 {
	raw := strings.TrimSpace(s.Store.Settings(ctx)["media.daily_quota_mb"])
	if raw == "" {
		return 0
	}
	mb, err := strconv.Atoi(raw)
	if err != nil || mb <= 0 {
		return 0
	}
	if mb > 1024*100 {
		mb = 1024 * 100
	}
	return int64(mb) << 20
}

// checkMediaQuota rejects an upload that would push the account over its daily
// allowance. When the quota is disabled it is a no-op.
func (s *Server) checkMediaQuota(ctx context.Context, u *model.User, add int64) error {
	quota := s.mediaDailyQuota(ctx)
	if quota <= 0 || u == nil {
		return nil
	}
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	used, err := s.Store.MediaBytesSince(ctx, u.ID, start)
	if err != nil {
		return nil // never block uploads on a stats failure
	}
	if used+add > quota {
		return fmt.Errorf("今日上传额度已用完（%d MB），请明天再试或联系管理员调整 media.daily_quota_mb", quota>>20)
	}
	return nil
}
