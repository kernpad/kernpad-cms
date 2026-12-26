package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/auth"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

type smartReviewItem struct {
	store.ReviewItem
	Priority          int    `json:"priority"`
	PriorityLevel     string `json:"priority_level"`
	PriorityLabel     string `json:"priority_label"`
	PriorityReason    string `json:"priority_reason"`
	AssigneeName      string `json:"assignee_name"`
	SuggestedUserID   string `json:"suggested_user_id"`
	SuggestedAssignee string `json:"suggested_assignee"`
	SuggestedReason   string `json:"suggested_reason"`
}

func splitCSV(v string) []string {
	out := []string{}
	for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '，' || r == '\n' || r == '\r' }) {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// autoRouteReview assigns a freshly queued review to the suggested approver
// when workflow.auto_route is enabled. It is best-effort: the review stays in
// the queue even when no approver can be suggested.
func (s *Server) autoRouteReview(ctx context.Context, contentID string) string {
	if s.DB == nil {
		return ""
	}
	if s.Store.Settings(ctx)["workflow.auto_route"] != "1" {
		return ""
	}
	it, err := s.Store.ReviewByContentID(ctx, contentID)
	if err != nil || it == nil {
		return ""
	}
	smart := s.smartReviewItems(ctx, []store.ReviewItem{*it})
	if len(smart) == 0 || smart[0].SuggestedUserID == "" {
		return ""
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.DB.ExecContext(ctx, `UPDATE kp_reviews SET assigned_to=?, updated_at=? WHERE content_id=?`, smart[0].SuggestedUserID, now, contentID); err != nil {
		return ""
	}
	return smart[0].SuggestedUserID
}

func durationSinceRFC3339(v string) time.Duration {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(v))
	if err != nil {
		return 0
	}
	return time.Since(t)
}

// smartReviewItems enriches the review queue with a deterministic priority
// score and an assignment suggestion. Nothing is persisted until the caller
// uses the routing endpoint with apply=true.
func (s *Server) smartReviewItems(ctx context.Context, items []store.ReviewItem) []smartReviewItem {
	st := s.Store.Settings(ctx)
	sensitive := splitCSV(st["workflow.sensitive_words"])
	users, _ := s.Store.ListUsers(ctx, "", 200)
	byID := map[string]model.User{}
	approvers := []model.User{}
	for _, u := range users {
		byID[u.ID] = u
		if u.Status != "disabled" && auth.Can(u.Role, auth.PermContentApprove) {
			approvers = append(approvers, u)
		}
	}
	// Current load per approver, used as a tie-breaker.
	load := map[string]int{}
	for _, it := range items {
		for _, id := range splitCSV(it.AssignedTo) {
			load[id]++
		}
	}
	slaHours := atoiDefault(st["workflow.sla_hours"], 24)
	if slaHours <= 0 {
		slaHours = 24
	}
	out := make([]smartReviewItem, 0, len(items))
	for _, it := range items {
		raw, _ := s.Store.ContentByID(ctx, it.ContentID)
		text := it.Title
		if raw != nil {
			text += "\n" + raw.ContentRaw
		}
		lower := strings.ToLower(text)
		links := strings.Count(lower, "http://") + strings.Count(lower, "https://")
		sensHits := 0
		for _, w := range sensitive {
			if w != "" && strings.Contains(lower, strings.ToLower(w)) {
				sensHits++
			}
		}
		waited := durationSinceRFC3339(it.RequestedAt)
		overdue := it.Overdue
		if it.DeadlineAt != "" {
			if t, err := time.Parse(time.RFC3339, it.DeadlineAt); err == nil && time.Now().After(t) {
				overdue = true
			}
		}
		if waited > time.Duration(slaHours)*time.Hour {
			overdue = true
		}
		score := 20
		reasons := []string{}
		if overdue {
			score += 45
			reasons = append(reasons, "已超时")
		}
		if waited > 24*time.Hour {
			score += 10
			reasons = append(reasons, "等待超过24小时")
		}
		if sensHits > 0 {
			add := sensHits * 15
			if add > 30 {
				add = 30
			}
			score += add
			reasons = append(reasons, "命中敏感词")
		}
		if links > 0 {
			add := links * 5
			if add > 15 {
				add = 15
			}
			score += add
			reasons = append(reasons, "含外部链接")
		}
		if score > 100 {
			score = 100
		}
		level := "normal"
		levelLabel := "普通"
		if score >= 75 {
			level, levelLabel = "urgent", "紧急"
		} else if score >= 50 {
			level, levelLabel = "high", "高"
		}
		if len(reasons) == 0 {
			reasons = append(reasons, "常规队列")
		}
		assigneeName := ""
		var suggestedID, suggestedName, suggestedReason string
		if ids := splitCSV(it.AssignedTo); len(ids) > 0 {
			names := []string{}
			for _, id := range ids {
				if u, ok := byID[id]; ok {
					names = append(names, u.Name())
				} else if id != "" {
					names = append(names, id)
				}
			}
			assigneeName = strings.Join(names, "、")
			if u, ok := byID[ids[0]]; ok {
				suggestedID, suggestedName = u.ID, u.Name()
				suggestedReason = "已指定审核人"
			}
		}
		if suggestedID == "" {
			candidate := model.User{}
			best := -1
			roleNames := splitCSV(it.Roles)
			for _, u := range approvers {
				if raw != nil && u.ID == raw.AuthorID {
					continue
				}
				if len(roleNames) > 0 {
					matched := false
					for _, rn := range roleNames {
						if strings.EqualFold(strings.TrimSpace(rn), u.Role) || strings.EqualFold(strings.TrimSpace(rn), u.Username) {
							matched = true
						}
					}
					if !matched {
						continue
					}
				}
				n := load[u.ID]
				if best == -1 || n < best || (n == best && candidate.ID > u.ID) {
					candidate, best = u, n
				}
			}
			if candidate.ID != "" {
				suggestedID, suggestedName = candidate.ID, candidate.Name()
				suggestedReason = "按审核权限与当前待审量匹配"
				if len(roleNames) > 0 {
					suggestedReason = "按审核角色匹配（当前待审 " + strconv.Itoa(best) + " 条）"
				} else {
					suggestedReason = "当前待审量最低（" + strconv.Itoa(best) + " 条）"
				}
			}
		}
		it.Overdue = overdue
		out = append(out, smartReviewItem{
			ReviewItem: it, Priority: score, PriorityLevel: level, PriorityLabel: levelLabel,
			PriorityReason: strings.Join(reasons, "、"), AssigneeName: assigneeName,
			SuggestedUserID: suggestedID, SuggestedAssignee: suggestedName, SuggestedReason: suggestedReason,
		})
	}
	return out
}

func (s *Server) apiReviewRoute(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermContentApprove) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	var req struct {
		IDs   []string `json:"ids"`
		Apply bool     `json:"apply"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "empty_ids", "请选择要分派的审核")
		return
	}
	if len(req.IDs) > 200 {
		req.IDs = req.IDs[:200]
	}
	items, _, err := s.Store.ListReviews(r.Context(), 200, 0, "", "", "", 0)
	if err != nil {
		storeErr(w, err)
		return
	}
	want := map[string]bool{}
	for _, id := range req.IDs {
		want[id] = true
	}
	selected := []store.ReviewItem{}
	for _, it := range items {
		if want[it.ContentID] {
			selected = append(selected, it)
		}
	}
	smart := s.smartReviewItems(r.Context(), selected)
	routed := 0
	now := time.Now().UTC().Format(time.RFC3339)
	for i, m := range smart {
		if !req.Apply {
			continue
		}
		sid := m.SuggestedUserID
		if sid == "" {
			continue
		}
		it := selected[i]
		if _, err := s.DB.ExecContext(r.Context(), `UPDATE kp_reviews SET assigned_to=?, updated_at=? WHERE content_id=?`, sid, now, it.ContentID); err != nil {
			continue
		}
		routed++
		s.audit(r, "content.review_route", "review", it.ContentID, "智能分派审核给 "+sid)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": smart, "routed": routed, "applied": req.Apply})
}
