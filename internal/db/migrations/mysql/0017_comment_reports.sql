CREATE TABLE IF NOT EXISTS kp_comment_reports (
  id         VARCHAR(26) NOT NULL PRIMARY KEY,
  comment_id VARCHAR(26) NOT NULL,
  reason     VARCHAR(64) NOT NULL,
  status     VARCHAR(16) NOT NULL DEFAULT 'open',
  ip_hash    VARCHAR(64) NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL,
  handled_at DATETIME,
  handled_by VARCHAR(26),
  KEY idx_comment_reports_status (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
