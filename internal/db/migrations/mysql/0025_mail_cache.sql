-- 0025: mail queue, reader email verification, shared cache epoch
ALTER TABLE kp_readers ADD COLUMN email_verified TINYINT NOT NULL DEFAULT 1;
CREATE TABLE IF NOT EXISTS kp_mail_queue (
  id VARCHAR(64) PRIMARY KEY,
  to_addr VARCHAR(255) NOT NULL DEFAULT '',
  subject VARCHAR(255) NOT NULL DEFAULT '',
  body_text TEXT NOT NULL,
  body_html TEXT NOT NULL,
  kind VARCHAR(64) NOT NULL DEFAULT '',
  status VARCHAR(32) NOT NULL DEFAULT 'queued',
  attempts INT NOT NULL DEFAULT 0,
  last_error VARCHAR(1000) NOT NULL DEFAULT '',
  next_attempt_at VARCHAR(40) NOT NULL DEFAULT '',
  created_at VARCHAR(40) NOT NULL DEFAULT '',
  sent_at VARCHAR(40) NOT NULL DEFAULT '',
  KEY idx_mail_queue_status (status, next_attempt_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS kp_cache_epoch (
  id INT PRIMARY KEY,
  epoch BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT IGNORE INTO kp_cache_epoch(id, epoch) VALUES (1, 0);
