ALTER TABLE kp_content ADD COLUMN IF NOT EXISTS lang TEXT NOT NULL DEFAULT '';
ALTER TABLE kp_content ADD COLUMN IF NOT EXISTS group_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_kp_content_group ON kp_content(group_id);
CREATE TABLE IF NOT EXISTS kp_search_logs (
  id TEXT PRIMARY KEY,
  query TEXT NOT NULL,
  results INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_kp_search_logs_created ON kp_search_logs(created_at);
