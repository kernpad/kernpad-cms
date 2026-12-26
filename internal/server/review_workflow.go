package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"kernpad/internal/auth"
	"kernpad/internal/mailer"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

var errReviewForbidden = errors.New("review step not assigned to this user")

// reviewSteps reads the configured multi-level workflow. An empty or invalid
// configuration falls back to a single generic approval step.
func (s *Server) reviewSteps(ctx context.Context) []store.ReviewStepRecord {
	st := s.Store.Settings(ctx)
	raw := strings.TrimSpace(st["workflow.steps"])
	if raw != "" {
		var steps []store.ReviewStepRecord
		if err := json.Unmarshal([]byte(raw), &steps); err == nil {
			clean := make([]store.ReviewStepRecord, 0, len(steps))
			for i, step := range steps {
				step.Name = strings.TrimSpace(step.Name)
				if step.Name == "" {
					step.Name = "第 " + string(rune('1'+i)) + " 级审核"
				}
				if step.SLAHours < 0 {
					step.SLAHours = 0
				}
				clean = append(clean, step)
			}
			if len(clean) > 0 {
				return clean
			}
		}
	}
	return []store.ReviewStepRecord{{Name: "编辑审核"}}
}

func (s *Server) reviewDefaultSLA(ctx context.Context) int {
	hours := atoiDefault(s.Store.Settings(ctx)["workflow.sla_hours"], 24)
	if hours <= 0 {
		hours = 24
	}
	return hours
}

// beginReview queues content into the first configured approval stage.
func (s *Server) beginReview(ctx context.Context, u *model.User, c *model.Content, note string) error {
	if u == nil || c == nil {
		return store.ErrNotFound
	}
	steps := s.reviewSteps(ctx)
	history := []store.ReviewHistoryEntry{{
		Step: 0, Name: steps[0].Name, Action: "submitted", UserID: u.ID,
		UserName: pickText(u.DisplayName, u.Username), Note: note,
		At: time.Now().UTC().Format(time.RFC3339),
	}}
	if err := s.Store.SetReviewWorkflow(ctx, c.ID, u.ID, note, steps, s.reviewDefaultSLA(ctx), history); err != nil {
		return err
	}
	// Optional automatic assignment: route to the least-loaded approver.
	s.autoRouteReview(ctx, c.ID)
	s.notifyReviewStep(context.Background(), c, steps[0], "requested", note)
	return nil
}

func (s *Server) reviewStepUsers(ctx context.Context, step store.ReviewStepRecord) []model.User {
	users, err := s.Store.ListUsers(ctx, "", 200)
	if err != nil {
		return nil
	}
	ids := map[string]bool{}
	for _, id := range step.ApproverIDs {
		if strings.TrimSpace(id) != "" {
			ids[strings.TrimSpace(id)] = true
		}
	}
	roles := map[string]bool{}
	for _, role := range step.Roles {
		if strings.TrimSpace(role) != "" {
			roles[strings.TrimSpace(role)] = true
		}
	}
	hasRestriction := len(ids) > 0 || len(roles) > 0
	out := []model.User{}
	for _, u := range users {
		if u.Status != "active" {
			continue
		}
		if hasRestriction {
			matched := ids[u.ID] || roles[u.Role]
			if !matched {
				continue
			}
		} else if !auth.Can(u.Role, auth.PermContentApprove) {
			continue
		}
		out = append(out, u)
	}
	return out
}

// stepAllowsUser checks whether u may approve the current step. Super admins
// may always act so a misconfigured workflow can never dead-lock the queue.
func (s *Server) stepAllowsUser(u *model.User, step store.ReviewStepRecord) bool {
	if u == nil {
		return false
	}
	if u.Role == model.RoleSuperAdmin {
		return true
	}
	if len(step.ApproverIDs) == 0 && len(step.Roles) == 0 {
		return auth.Can(u.Role, auth.PermContentApprove)
	}
	for _, id := range step.ApproverIDs {
		if id == u.ID {
			return true
		}
	}
	for _, role := range step.Roles {
		if role == u.Role {
			return true
		}
	}
	return false
}

// reviewCurrentStep returns the configured step for a pending review item.
func (s *Server) reviewCurrentStep(ctx context.Context, it *store.ReviewItem) (store.ReviewStepRecord, int) {
	steps := s.reviewSteps(ctx)
	idx := 0
	if it != nil && it.CurrentStep >= 0 && it.CurrentStep < len(steps) {
		idx = it.CurrentStep
	}
	return steps[idx], idx
}

// reviewCanAct reports whether u is allowed to approve/reject the content's
// current workflow stage. Non-pending items are treated as allowed here and
// rejected by the caller with not_pending.
func (s *Server) reviewCanAct(ctx context.Context, u *model.User, contentID string) bool {
	it, err := s.Store.ReviewByContentID(ctx, contentID)
	if err != nil {
		return true
	}
	step, _ := s.reviewCurrentStep(ctx, it)
	return s.stepAllowsUser(u, step)
}

// notifyReviewStep writes in-app notifications and, when mail is configured,
// emails the users assigned to the current stage.
func (s *Server) notifyReviewStep(ctx context.Context, c *model.Content, step store.ReviewStepRecord, kind, note string) {
	if c == nil {
		return
	}
	users := s.reviewStepUsers(ctx, step)
	link := "/admin/review?focus=" + c.ID
	for _, u := range users {
		_ = s.Store.AddNotification(ctx, u.ID, "review."+kind, "内容待审核 · "+step.Name, c.Title, link)
	}
	s.pushToAdmins("内容待审核", c.Title, link)
	go func() {
		mctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		st := s.Store.Settings(mctx)
		cfg := mailer.FromSettings(st)
		if !cfg.Ready() || len(users) == 0 {
			return
		}
		site := pickText(st["site.title"], "Kernpad")
		base := strings.TrimRight(s.Cfg.BaseURL, "/")
		if base == "" {
			base = strings.TrimRight(st["site.url"], "/")
		}
		msg := mailer.ReviewRequested(site, c.Title, c.AuthorName, note, base+"/admin/review")
		msg = s.applyMailTpl(mctx, "review", msg, map[string]string{
			"site": site, "title": c.Title, "author": c.AuthorName, "note": note, "link": base + "/admin/review",
		})
		for _, u := range users {
			if u.Email != "" {
				_ = s.sendMail(mctx, u.Email, msg)
			}
		}
	}()
}

// approveReview advances one stage or publishes the content when the last
// stage is approved. It returns the resulting review state.
func (s *Server) approveReview(ctx context.Context, c *model.Content, u *model.User, note string) (string, string, error) {
	it, err := s.Store.ReviewByContentID(ctx, c.ID)
	if err != nil {
		return "", "", errReviewNotPending
	}
	step, idx := s.reviewCurrentStep(ctx, it)
	if !s.stepAllowsUser(u, step) {
		return "", "", errReviewForbidden
	}
	var hist []store.ReviewHistoryEntry
	_ = json.Unmarshal([]byte(it.History), &hist)
	hist = append(hist, store.ReviewHistoryEntry{
		Step: idx + 1, Name: step.Name, Action: "approved", UserID: u.ID,
		UserName: pickText(u.DisplayName, u.Username), Note: note,
		At: time.Now().UTC().Format(time.RFC3339),
	})
	rawHist, _ := json.Marshal(hist)
	steps := s.reviewSteps(ctx)
	if idx+1 < len(steps) {
		next := steps[idx+1]
		sla := next.SLAHours
		if sla <= 0 {
			sla = s.reviewDefaultSLA(ctx)
		}
		deadline := time.Now().UTC().Add(time.Duration(sla) * time.Hour).Format(time.RFC3339)
		if err := s.Store.UpdateReviewStage(ctx, c.ID, idx+1, next.Name,
			strings.Join(next.ApproverIDs, ","), strings.Join(next.Roles, ","), deadline, string(rawHist)); err != nil {
			return "", "", err
		}
		s.notifyReviewStep(ctx, c, next, "requested", note)
		return StatusPendingReview, next.Name, nil
	}
	if err := s.Store.SetContentStatus(ctx, c.ID, model.ContentPublished); err != nil {
		return "", "", err
	}
	_ = s.Store.ClearReview(ctx, c.ID)
	if saved, err := s.Store.ContentByID(ctx, c.ID); err == nil {
		*c = *saved
	}
	s.notifyPublished(ctx, c)
	if c.AuthorID != "" && c.AuthorID != u.ID {
		_ = s.Store.AddNotification(ctx, c.AuthorID, "review.approved", "内容已通过审核", c.Title, "/admin/content/"+c.ID)
	}
	return model.ContentPublished, step.Name, nil
}

func reviewErrorResponse(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errReviewNotPending):
		writeError(w, http.StatusBadRequest, "not_pending", "这条内容不在待审核状态")
	case errors.Is(err, errReviewForbidden):
		writeError(w, http.StatusForbidden, "not_assigned", "当前审核步骤没有分配给该账号")
	default:
		writeError(w, http.StatusInternalServerError, "review_failed", err.Error())
	}
}
