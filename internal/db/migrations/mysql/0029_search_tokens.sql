-- 0029: inverted search token index for cross-driver CJK search
CREATE TABLE IF NOT EXISTS kp_search_tokens (
  content_id VARCHAR(64) NOT NULL,
  token VARCHAR(191) NOT NULL,
  PRIMARY KEY (content_id, token),
  INDEX idx_kp_search_tokens_token (token)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
