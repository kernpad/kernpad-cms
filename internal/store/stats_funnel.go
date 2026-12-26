package store

import (
	"context"
	"time"
)

// Funnel is the conversion summary for the analytics page.
type Funnel struct {
	Days        int     `json:"days"`
	Views       int     `json:"views"`
	PostViews   int     `json:"post_views"`
	Comments    int     `json:"comments"`
	CommentRate float64 `json:"comment_rate"`
	DaysCovered int     `json:"days_covered"`
}

// StatsFunnel aggregates site views, article views and comments for the window.
func (s *Store) StatsFunnel(ctx context.Context, days int) (*Funnel, error) {
	if days <= 0 || days > 365 {
		days = 30
	}
	from := time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02")
	f := &Funnel{Days: days}
	row := s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(views),0), COUNT(DISTINCT day)
		FROM kp_stats_daily WHERE day >= ? AND target = 'site'`, s.DB.D.Rebind(from))
	_ = row.Scan(&f.Views, &f.DaysCovered)
	row = s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(views),0)
		FROM kp_stats_daily WHERE day >= ? AND target LIKE '/posts/%'`, s.DB.D.Rebind(from))
	_ = row.Scan(&f.PostViews)
	row = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_comments WHERE created_at >= ?`, s.DB.D.Rebind(from))
	_ = row.Scan(&f.Comments)
	if f.Views > 0 {
		f.CommentRate = float64(f.Comments) / float64(f.Views)
	}
	return f, nil
}
