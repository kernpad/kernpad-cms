-- 0028: restore drill run history
CREATE TABLE IF NOT EXISTS kp_drill_runs (
  id VARCHAR(64) PRIMARY KEY,
  trigger_source VARCHAR(32) NOT NULL DEFAULT '',
  status VARCHAR(32) NOT NULL DEFAULT '',
  backup VARCHAR(255) NOT NULL DEFAULT '',
  summary TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  duration_ms BIGINT NOT NULL DEFAULT 0,
  created_at VARCHAR(40) NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_kp_drill_runs_created ON kp_drill_runs(created_at);
