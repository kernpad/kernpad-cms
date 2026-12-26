-- 0027: shared page cache for multi-instance deployments
CREATE TABLE IF NOT EXISTS kp_page_cache (
  cache_key VARCHAR(128) PRIMARY KEY,
  body LONGBLOB NOT NULL,
  headers TEXT NOT NULL,
  expires_at BIGINT NOT NULL DEFAULT 0,
  epoch BIGINT NOT NULL DEFAULT 0,
  created_at VARCHAR(40) NOT NULL DEFAULT '',
  INDEX idx_kp_page_cache_expires (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
