package server

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"kernpad/internal/mailer"
)

// SLA reminders are throttled in-process: at most one batch every six hours,
// even though the scheduler ticks every thirty minutes.
var (
	slaMu       sync.Mutex
	slaLastSent = map[string]time.Time{}
)

// runReviewSLA reminds the current stage's assigned approvers when a review
// item passes its per-stage deadline (or the legacy global SLA).
func (s *Server) runReviewSLA(ctx context.Context) {
	st := s.Store.Settings(ctx)
	if st["workflow.sla_remind"] != "1" {
		return
	}
	hours, _ := strconv.Atoi(strings.TrimSpace(st["workflow.sla_hours"]))
	if hours <= 0 {
		hours = 24
	}
	items, _, err := s.Store.ListReviews(ctx, 200, 0, "", "", "", 0)
	if err != nil || len(items) == 0 {
		return
	}
	cfg := mailer.FromSettings(st)
	site := pickText(st["site.title"], "Kernpad")
	link := strings.TrimRight(s.Cfg.BaseURL, "/") + "/admin/review"
	now := time.Now().UTC()
	for _, it := range items {
		deadline := time.Time{}
		if it.DeadlineAt != "" {
			deadline, _ = time.Parse(time.RFC3339, it.DeadlineAt)
		}
		if deadline.IsZero() {
			if t, err := time.Parse(time.RFC3339, it.RequestedAt); err == nil {
				deadline = t.Add(time.Duration(hours) * time.Hour)
			}
		}
		if deadline.IsZero() || deadline.After(now) {
			continue
		}
		slaMu.Lock()
		last := slaLastSent[it.ContentID]
		if time.Since(last) < 6*time.Hour {
			slaMu.Unlock()
			continue
		}
		slaMu.Unlock()
		step, _ := s.reviewCurrentStep(ctx, &it)
		users := s.reviewStepUsers(ctx, step)
		overdueHours := int(now.Sub(deadline).Hours())
		if overdueHours < 0 {
			overdueHours = 0
		}
		for _, u := range users {
			_ = s.Store.AddNotification(ctx, u.ID, "review.overdue", "审核已超时 · "+step.Name, it.Title, "/admin/review?focus="+it.ContentID)
		}
		sent := 0
		if cfg.Ready() {
			msg := mailer.ReviewOverdue(site, []mailer.OverdueItem{{Title: it.Title, Author: it.AuthorName, Hours: overdueHours}}, link)
			for _, u := range users {
				if u.Email == "" {
					continue
				}
				if err := s.sendMail(ctx, u.Email, msg); err == nil {
					sent++
				}
			}
		}
		slaMu.Lock()
		slaLastSent[it.ContentID] = time.Now()
		slaMu.Unlock()
		if sent > 0 {
			s.Logger.Info("review SLA reminder mailed", "content", it.ContentID, "step", step.Name, "to", sent)
		}
	}
}
