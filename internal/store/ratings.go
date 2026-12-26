package store

import (
	"context"
	"time"
)

// RatingSummary is the aggregate score of one market item.
type RatingSummary struct {
	Average      float64        `json:"average"`
	Count        int            `json:"count"`
	Mine         int            `json:"mine,omitempty"`
	Distribution map[string]int `json:"distribution,omitempty"`
}

// RateMarketItem upserts one user's 1-5 score for a plugin/theme.
func (s *Store) RateMarketItem(ctx context.Context, kind, targetID, userID string, score int) error {
	if score < 1 {
		score = 1
	}
	if score > 5 {
		score = 5
	}
	_, err := s.DB.ExecContext(ctx,
		`DELETE FROM kp_market_ratings WHERE kind=? AND target_id=? AND user_id=?`, kind, targetID, userID)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx,
		`INSERT INTO kp_market_ratings (id, kind, target_id, user_id, score, created_at) VALUES (?,?,?,?,?,?)`,
		newID(), kind, targetID, userID, score, time.Now().UTC().Format("2006-01-02T15:04:05Z"))
	return err
}

// DeleteMarketRating removes one user's score (admin moderation).
func (s *Store) DeleteMarketRating(ctx context.Context, kind, targetID, userID string) (int64, error) {
	res, err := s.DB.ExecContext(ctx,
		`DELETE FROM kp_market_ratings WHERE kind=? AND target_id=? AND user_id=?`, kind, targetID, userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MarketRatings returns aggregates for a kind, plus the caller's own scores
// and the 1-5 score distribution.
func (s *Store) MarketRatings(ctx context.Context, kind, userID string) (map[string]RatingSummary, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT target_id, AVG(score), COUNT(*) FROM kp_market_ratings WHERE kind=? GROUP BY target_id`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]RatingSummary{}
	for rows.Next() {
		var id string
		var avg float64
		var n int
		if err := rows.Scan(&id, &avg, &n); err != nil {
			return nil, err
		}
		out[id] = RatingSummary{Average: avg, Count: n, Distribution: map[string]int{}}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	dist, err := s.DB.QueryContext(ctx,
		`SELECT target_id, score, COUNT(*) FROM kp_market_ratings WHERE kind=? GROUP BY target_id, score`, kind)
	if err == nil {
		defer dist.Close()
		for dist.Next() {
			var id string
			var score, n int
			if dist.Scan(&id, &score, &n) == nil {
				r := out[id]
				if r.Distribution == nil {
					r.Distribution = map[string]int{}
				}
				r.Distribution[itoa(score)] = n
				out[id] = r
			}
		}
	}
	if userID != "" {
		mine, err := s.DB.QueryContext(ctx,
			`SELECT target_id, score FROM kp_market_ratings WHERE kind=? AND user_id=?`, kind, userID)
		if err == nil {
			defer mine.Close()
			for mine.Next() {
				var id string
				var sc int
				if mine.Scan(&id, &sc) == nil {
					r := out[id]
					r.Mine = sc
					out[id] = r
				}
			}
		}
	}
	return out, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
