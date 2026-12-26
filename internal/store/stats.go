package store

import (
	"context"
	"strings"
	"time"
)

// StatsPoint is one day of site traffic.
type StatsPoint struct {
	Day     string `json:"day"`
	Views   int64  `json:"views"`
	Uniques int64  `json:"uniques"`
}

// StatsTop is one popular content entry.
type StatsTop struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
	Views int64  `json:"views"`
}

// StatsRef is one referrer host.
type StatsRef struct {
	Host  string `json:"host"`
	Views int64  `json:"views"`
}

// StatsOverview is the dashboard payload.
type StatsOverview struct {
	Days    int          `json:"days"`
	Views   int64        `json:"views"`
	Uniques int64        `json:"uniques"`
	Today   int64        `json:"today"`
	Series  []StatsPoint `json:"series"`
	Top     []StatsTop   `json:"top"`
	Refs    []StatsRef   `json:"refs"`
}

func statDay(t time.Time) string { return t.Format("2006-01-02") }

// RecordView bumps one page view. It is deliberately non-transactional: a lost
// increment under a race is acceptable for analytics, while blocking writers
// would not be. Unique visitors are counted through kp_stats_visitors.
func (s *Store) RecordView(ctx context.Context, target, visitor, refHost string) error {
	if target == "" {
		target = "site"
	}
	day := statDay(time.Now())
	targets := []string{target}
	if target != "site" {
		targets = append(targets, "site")
	}
	for _, tg := range targets {
		if err := s.bumpStat(ctx, "kp_stats_daily", "views", day, tg); err != nil {
			return err
		}
		if visitor == "" {
			continue
		}
		q := s.DB.D.InsertIgnore("kp_stats_visitors", "day", "visitor", "target")
		res, err := s.DB.ExecContext(ctx, q, day, visitor, tg)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			if err := s.bumpStat(ctx, "kp_stats_daily", "uniques", day, tg); err != nil {
				return err
			}
		}
	}
	if h := strings.TrimSpace(refHost); h != "" && h != "本站" {
		if err := s.bumpRef(ctx, day, h); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) bumpStat(ctx context.Context, table, col, day, target string) error {
	q := "UPDATE " + table + " SET " + col + "=" + col + "+1 WHERE day=? AND target=?"
	res, err := s.DB.ExecContext(ctx, q, day, target)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	cols := "day,target," + col
	vals := "?,?,1"
	if col == "uniques" {
		_, err = s.DB.ExecContext(ctx, "INSERT INTO "+table+"("+cols+",views) VALUES(?,?,1,0)", day, target)
		return ignoreDup(err)
	}
	_, err = s.DB.ExecContext(ctx, "INSERT INTO "+table+"("+cols+") VALUES("+vals+")", day, target)
	if err != nil {
		// Concurrent insert: fall back to an update so the view is not lost.
		_, e2 := s.DB.ExecContext(ctx, q, day, target)
		return e2
	}
	return nil
}

func (s *Store) bumpRef(ctx context.Context, day, host string) error {
	q := "UPDATE kp_stats_refs SET views=views+1 WHERE day=? AND host=?"
	res, err := s.DB.ExecContext(ctx, q, day, host)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = s.DB.ExecContext(ctx, "INSERT INTO kp_stats_refs(day,host,views) VALUES(?,?,1)", day, host)
	if err != nil {
		_, e2 := s.DB.ExecContext(ctx, q, day, host)
		return e2
	}
	return nil
}

func ignoreDup(err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate") {
		return nil
	}
	return err
}

// StatsOverview aggregates the last days of traffic for the dashboard.
func (s *Store) StatsOverview(ctx context.Context, days int) (*StatsOverview, error) {
	if days < 1 {
		days = 14
	}
	if days > 90 {
		days = 90
	}
	start := time.Now().AddDate(0, 0, -(days - 1))
	startDay := statDay(start)
	out := &StatsOverview{Days: days, Series: []StatsPoint{}, Top: []StatsTop{}, Refs: []StatsRef{}}

	rows, err := s.DB.QueryContext(ctx, "SELECT day, views, uniques FROM kp_stats_daily WHERE target='site' AND day>=? ORDER BY day", startDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byDay := map[string]*StatsPoint{}
	for rows.Next() {
		var p StatsPoint
		if err := rows.Scan(&p.Day, &p.Views, &p.Uniques); err != nil {
			return nil, err
		}
		cp := p
		byDay[p.Day] = &cp
		out.Views += p.Views
		out.Uniques += p.Uniques
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := 0; i < days; i++ {
		d := statDay(start.AddDate(0, 0, i))
		if p, ok := byDay[d]; ok {
			out.Series = append(out.Series, *p)
		} else {
			out.Series = append(out.Series, StatsPoint{Day: d})
		}
	}
	today := statDay(time.Now())
	if p, ok := byDay[today]; ok {
		out.Today = p.Views
	}

	tops, err := s.DB.QueryContext(ctx, `SELECT d.target, COALESCE(c.title,''), COALESCE(c.slug,''), SUM(d.views) AS v
FROM kp_stats_daily d LEFT JOIN kp_content c ON c.id=d.target
WHERE d.target<>'site' AND d.day>=? GROUP BY d.target, c.title, c.slug ORDER BY v DESC LIMIT 8`, startDay)
	if err != nil {
		return nil, err
	}
	defer tops.Close()
	for tops.Next() {
		var t StatsTop
		var slug string
		if err := tops.Scan(&t.ID, &t.Title, &slug, &t.Views); err != nil {
			return nil, err
		}
		if t.Title == "" {
			t.Title = "（已删除内容）"
		}
		t.Path = "/" + slug
		out.Top = append(out.Top, t)
	}
	if err := tops.Err(); err != nil {
		return nil, err
	}

	refs, err := s.DB.QueryContext(ctx, "SELECT host, SUM(views) AS v FROM kp_stats_refs WHERE day>=? GROUP BY host ORDER BY v DESC LIMIT 8", startDay)
	if err != nil {
		return nil, err
	}
	defer refs.Close()
	for refs.Next() {
		var r StatsRef
		if err := refs.Scan(&r.Host, &r.Views); err != nil {
			return nil, err
		}
		out.Refs = append(out.Refs, r)
	}
	return out, refs.Err()
}
