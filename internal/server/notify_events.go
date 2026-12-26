package server

import (
	"context"
	"strings"
)

// imEventLabel maps an internal event key to a Chinese label (used in logs).
var imEventLabel = map[string]string{
	"publish":  "内容发布",
	"comment":  "新评论",
	"review":   "待审核",
	"security": "安全告警",
	"backup":   "备份异常",
	"smoke":    "体检告警",
}

const defaultIMEvents = "publish,comment,review,security,backup,smoke"

// imEventEnabled reports whether the given event is subscribed in settings.
// Empty setting means "all"; "all" is also accepted.
func (s *Server) imEventEnabled(ctx context.Context, event string) bool {
	raw := strings.TrimSpace(s.Store.Settings(ctx)["notifications.im_events"])
	if raw == "" {
		raw = defaultIMEvents
	}
	if raw == "all" || raw == "*" {
		return true
	}
	for _, part := range strings.Split(raw, ",") {
		if strings.EqualFold(strings.TrimSpace(part), event) {
			return true
		}
	}
	return false
}

// notifyIMEvent pushes one notification to every configured IM channel when
// the event type is subscribed. It never blocks the request path.
func (s *Server) notifyIMEvent(ctx context.Context, event, text string) {
	if !s.imEventEnabled(ctx, event) {
		return
	}
	if label, ok := imEventLabel[event]; ok {
		text = "【" + label + "】" + text
	}
	s.notifyIMAsync(text)
}
