package store

import (
	"context"
	"strings"
)

// LikeComment records one like per (comment, ip hash). It returns the total
// count for the comment and whether a new row was inserted.
func (s *Store) LikeComment(ctx context.Context, commentID, ipHash string) (int, bool, error) {
	if strings.TrimSpace(commentID) == "" || strings.TrimSpace(ipHash) == "" {
		return 0, false, nil
	}
	q := s.DB.D.InsertIgnore("kp_comment_likes", "comment_id", "ip_hash", "created_at")
	_, err := s.DB.ExecContext(ctx, q, commentID, ipHash, Now())
	if err != nil {
		return 0, false, err
	}
	var n int
	if err := s.DB.QueryRowContext(ctx,
		s.DB.D.Rebind(`SELECT COUNT(*) FROM kp_comment_likes WHERE comment_id = ?`), commentID).Scan(&n); err != nil {
		return 0, false, err
	}
	return n, true, nil
}

// UnlikeComment removes one IP's like from a comment and returns the remaining
// count. It is safe to call when the like does not exist.
func (s *Store) UnlikeComment(ctx context.Context, commentID, ipHash string) (int, error) {
	if strings.TrimSpace(commentID) == "" || strings.TrimSpace(ipHash) == "" {
		return 0, nil
	}
	q := s.DB.D.Rebind(`DELETE FROM kp_comment_likes WHERE comment_id = ? AND ip_hash = ?`)
	if _, err := s.DB.ExecContext(ctx, q, commentID, ipHash); err != nil {
		return 0, err
	}
	var n int
	if err := s.DB.QueryRowContext(ctx,
		s.DB.D.Rebind(`SELECT COUNT(*) FROM kp_comment_likes WHERE comment_id = ?`), commentID).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// CommentLikeCounts returns counts for the given comment ids.
func (s *Store) CommentLikeCounts(ctx context.Context, ids []string) (map[string]int, error) {
	out := map[string]int{}
	if len(ids) == 0 {
		return out, nil
	}
	holders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		holders[i] = "?"
		args[i] = id
	}
	q := s.DB.D.Rebind(`SELECT comment_id, COUNT(*) FROM kp_comment_likes WHERE comment_id IN (` + strings.Join(holders, ",") + `) GROUP BY comment_id`)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err == nil {
			out[id] = n
		}
	}
	return out, rows.Err()
}
