-- 0029: inverted search token index for cross-driver CJK search
CREATE TABLE IF NOT EXISTS kp_search_tokens (
  content_id VARCHAR(64) NOT NULL,
  token VARCHAR(191) NOT NULL,
  PRIMARY KEY (content_id, token)
);
CREATE INDEX IF NOT EXISTS idx_kp_search_tokens_token ON kp_search_tokens(token);
