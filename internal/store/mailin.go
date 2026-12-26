package store

import (
	"context"
	"time"
)

// MarkMailinSeen remembers a processed IMAP Message-ID so a re-sync never
// creates duplicate drafts.
func (s *Store) MarkMailinSeen(ctx context.Context, messageID string) error {
	_, err := s.DB.ExecContext(ctx, s.DB.D.InsertIgnore("kp_mailin_seen", "message_id", "created_at"),
		messageID, FormatTime(time.Now().UTC()))
	return err
}

// MailinSeen reports whether a Message-ID was already imported.
func (s *Store) MailinSeen(ctx context.Context, messageID string) bool {
	var n int
	q := s.DB.D.Rebind(`SELECT COUNT(*) FROM kp_mailin_seen WHERE message_id = ?`)
	_ = s.DB.QueryRowContext(ctx, q, messageID).Scan(&n)
	return n > 0
}
