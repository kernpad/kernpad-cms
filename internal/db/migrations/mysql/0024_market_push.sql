-- 0024: market center, push subscriptions
CREATE TABLE IF NOT EXISTS kp_market_entries (
  id VARCHAR(64) PRIMARY KEY,
  kind VARCHAR(32) NOT NULL DEFAULT 'plugin',
  name VARCHAR(191) NOT NULL DEFAULT '',
  version VARCHAR(64) NOT NULL DEFAULT '',
  description VARCHAR(1000) NOT NULL DEFAULT '',
  author VARCHAR(191) NOT NULL DEFAULT '',
  package_url VARCHAR(1000) NOT NULL DEFAULT '',
  file VARCHAR(255) NOT NULL DEFAULT '',
  sha256 VARCHAR(128) NOT NULL DEFAULT '',
  downloads INT NOT NULL DEFAULT 0,
  status VARCHAR(32) NOT NULL DEFAULT 'active',
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  KEY idx_market_entries_kind (kind, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS kp_market_reports (
  id VARCHAR(64) PRIMARY KEY,
  entry_id VARCHAR(64) NOT NULL DEFAULT '',
  reason VARCHAR(1000) NOT NULL DEFAULT '',
  contact VARCHAR(191) NOT NULL DEFAULT '',
  status VARCHAR(32) NOT NULL DEFAULT 'open',
  created_at VARCHAR(40) NOT NULL,
  resolved_at VARCHAR(40) NOT NULL DEFAULT ''
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS kp_push_subscriptions (
  id VARCHAR(64) PRIMARY KEY,
  user_id VARCHAR(64) NOT NULL DEFAULT '',
  endpoint TEXT NOT NULL,
  p256dh VARCHAR(255) NOT NULL DEFAULT '',
  auth VARCHAR(128) NOT NULL DEFAULT '',
  user_agent VARCHAR(255) NOT NULL DEFAULT '',
  created_at VARCHAR(40) NOT NULL,
  KEY idx_push_subs_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
