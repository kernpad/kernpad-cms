package store

import (
	"context"
)

// SetContentCategory replaces the (single) category of a content item while
// keeping its tags. Bulk "move category" uses this per item so permissions and
// audit still apply to every affected row.
func (s *Store) SetContentCategory(ctx context.Context, contentID, categoryID string) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM kp_content_taxonomy WHERE content_id=? AND taxonomy_id IN (SELECT id FROM kp_taxonomy WHERE kind='category')`, contentID); err != nil {
		return err
	}
	if categoryID == "" {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, s.DB.D.InsertIgnore("kp_content_taxonomy", "content_id", "taxonomy_id"), contentID, categoryID)
	return err
}

// AddContentTags appends tags without touching existing ones.
func (s *Store) AddContentTags(ctx context.Context, contentID string, tagIDs []string) error {
	for _, id := range tagIDs {
		if id == "" {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, s.DB.D.InsertIgnore("kp_content_taxonomy", "content_id", "taxonomy_id"), contentID, id); err != nil {
			return err
		}
	}
	return nil
}

// TagIDsForContent returns taxonomy ids of a given kind attached to content.
func (s *Store) TagIDsForContent(ctx context.Context, contentID, kind string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT ct.taxonomy_id FROM kp_content_taxonomy ct
		JOIN kp_taxonomy t ON t.id=ct.taxonomy_id WHERE ct.content_id=? AND t.kind=?`, contentID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
