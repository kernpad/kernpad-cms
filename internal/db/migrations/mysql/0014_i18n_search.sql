ALTER TABLE kp_content ADD COLUMN lang VARCHAR(16) NOT NULL DEFAULT '';
ALTER TABLE kp_content ADD COLUMN group_id VARCHAR(26) NOT NULL DEFAULT '';
CREATE INDEX idx_kp_content_group ON kp_content(group_id);
CREATE TABLE IF NOT EXISTS kp_search_logs (
  id VARCHAR(26) PRIMARY KEY,
  query VARCHAR(200) NOT NULL,
  results INT NOT NULL DEFAULT 0,
  created_at VARCHAR(32) NOT NULL
);
CREATE INDEX idx_kp_search_logs_created ON kp_search_logs(created_at);
