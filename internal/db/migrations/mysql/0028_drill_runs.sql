-- 0028: restore drill run history
CREATE TABLE IF NOT EXISTS kp_drill_runs (
  id VARCHAR(64) PRIMARY KEY,
  trigger_source VARCHAR(32) NOT NULL DEFAULT '',
  status VARCHAR(32) NOT NULL DEFAULT '',
  backup VARCHAR(255) NOT NULL DEFAULT '',
  summary TEXT NOT NULL,
  error TEXT NOT NULL,
  duration_ms BIGINT NOT NULL DEFAULT 0,
  created_at VARCHAR(40) NOT NULL DEFAULT '',
  INDEX idx_kp_drill_runs_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
