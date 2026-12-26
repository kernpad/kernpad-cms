-- 0025: mail queue, reader email verification, shared cache epoch
ALTER TABLE kp_readers ADD COLUMN email_verified INTEGER NOT NULL DEFAULT 1;
CREATE TABLE IF NOT EXISTS kp_mail_queue (
  id TEXT PRIMARY KEY,
  to_addr TEXT NOT NULL DEFAULT '',
  subject TEXT NOT NULL DEFAULT '',
  body_text TEXT NOT NULL DEFAULT '',
  body_html TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'queued',
  attempts INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  next_attempt_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL DEFAULT '',
  sent_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_mail_queue_status ON kp_mail_queue(status, next_attempt_at);
CREATE TABLE IF NOT EXISTS kp_cache_epoch (
  id INTEGER PRIMARY KEY,
  epoch INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO kp_cache_epoch(id, epoch) VALUES (1, 0);
