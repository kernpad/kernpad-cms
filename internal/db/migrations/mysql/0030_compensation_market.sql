-- 0030: compensation queue and market publisher operations
CREATE TABLE IF NOT EXISTS kp_compensation (
  id VARCHAR(64) PRIMARY KEY,
  kind VARCHAR(64) NOT NULL,
  payload TEXT,
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  attempts INT NOT NULL DEFAULT 0,
  next_attempt_at VARCHAR(32) NOT NULL,
  last_error TEXT,
  created_at VARCHAR(32) NOT NULL,
  updated_at VARCHAR(32) NOT NULL,
  INDEX idx_kp_compensation_due (status, next_attempt_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS kp_market_publishers (
  id VARCHAR(64) PRIMARY KEY,
  name VARCHAR(191) NOT NULL,
  contact VARCHAR(191),
  website VARCHAR(255),
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  notes TEXT,
  created_at VARCHAR(32) NOT NULL,
  updated_at VARCHAR(32) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS kp_market_entry_meta (
  entry_id VARCHAR(64) PRIMARY KEY,
  publisher_id VARCHAR(64),
  screenshot_url VARCHAR(255),
  verified_at VARCHAR(32),
  created_at VARCHAR(32) NOT NULL,
  updated_at VARCHAR(32) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
