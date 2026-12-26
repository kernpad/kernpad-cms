package store

import (
	"context"
	"time"
)

// RatingPerson is one user's rating for admin moderation.
type RatingPerson struct {
	UserID    string    `json:"user_id"`
	Username  string    `json:"username"`
	Score     int       `json:"score"`
	CreatedAt time.Time `json:"created_at"`
}

func parseRatingTime(v any) time.Time {
	switch t := v.(type) {
	case time.Time:
		return t
	case []byte:
		return parseRatingTime(string(t))
	case string:
		for _, layout := range []string{"2006-01-02T15:04:05Z", "2006-01-02 15:04:05", time.RFC3339} {
			if parsed, err := time.Parse(layout, t); err == nil {
				return parsed
			}
		}
	}
	return time.Time{}
}

// MarketRatingPeople lists every rating of one target, newest first.
func (s *Store) MarketRatingPeople(ctx context.Context, kind, targetID string) ([]RatingPerson, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT r.user_id, COALESCE(NULLIF(u.display_name,''), u.username, ''), r.score, r.created_at
		 FROM kp_market_ratings r LEFT JOIN kp_users u ON u.id = r.user_id
		 WHERE r.kind=? AND r.target_id=? ORDER BY r.created_at DESC`, kind, targetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RatingPerson, 0)
	for rows.Next() {
		var p RatingPerson
		var raw any
		if err := rows.Scan(&p.UserID, &p.Username, &p.Score, &raw); err != nil {
			return nil, err
		}
		p.CreatedAt = parseRatingTime(raw)
		out = append(out, p)
	}
	return out, rows.Err()
}
