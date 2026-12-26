package store

import (
	"context"
	"sort"
	"strings"
)

// SetMediaFolder moves one media item into a folder ("" = root).
func (s *Store) SetMediaFolder(ctx context.Context, id, folder string) error {
	folder = strings.TrimSpace(folder)
	if len([]rune(folder)) > 60 {
		folder = string([]rune(folder)[:60])
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_media SET folder=? WHERE id=?`, folder, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MediaFolders returns every non-empty folder name with its item count.
type MediaFolder struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (s *Store) MediaFolders(ctx context.Context) ([]MediaFolder, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT folder, COUNT(*) FROM kp_media WHERE folder<>'' GROUP BY folder ORDER BY folder`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MediaFolder{}
	for rows.Next() {
		var f MediaFolder
		if err := rows.Scan(&f.Name, &f.Count); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, rows.Err()
}
