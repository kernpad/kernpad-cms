CREATE TABLE IF NOT EXISTS kp_comment_reports (
  id         TEXT NOT NULL PRIMARY KEY,
  comment_id TEXT NOT NULL,
  reason     TEXT NOT NULL,
  status     TEXT NOT NULL DEFAULT 'open',
  ip_hash    TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMP NOT NULL,
  handled_at TIMESTAMP,
  handled_by TEXT
);
CREATE INDEX IF NOT EXISTS idx_comment_reports_status ON kp_comment_reports(status, created_at);
