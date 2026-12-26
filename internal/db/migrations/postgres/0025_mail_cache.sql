-- 0025: mail queue, reader email verification, shared cache epoch
ALTER TABLE kp_readers ADD COLUMN email_verified BOOLEAN NOT NULL DEFAULT TRUE;
CREATE TABLE IF NOT EXISTS kp_mail_queue (
  id VARCHAR(64) PRIMARY KEY,
  to_addr VARCHAR(255) NOT NULL DEFAULT '',
  subject VARCHAR(255) NOT NULL DEFAULT '',
  body_text TEXT NOT NULL DEFAULT '',
  body_html TEXT NOT NULL DEFAULT '',
  kind VARCHAR(64) NOT NULL DEFAULT '',
  status VARCHAR(32) NOT NULL DEFAULT 'queued',
  attempts INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  next_attempt_at VARCHAR(40) NOT NULL DEFAULT '',
  created_at VARCHAR(40) NOT NULL DEFAULT '',
  sent_at VARCHAR(40) NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_mail_queue_status ON kp_mail_queue(status, next_attempt_at);
CREATE TABLE IF NOT EXISTS kp_cache_epoch (
  id INTEGER PRIMARY KEY,
  epoch BIGINT NOT NULL DEFAULT 0
);
INSERT INTO kp_cache_epoch(id, epoch) VALUES (1, 0) ON CONFLICT (id) DO NOTHING;
