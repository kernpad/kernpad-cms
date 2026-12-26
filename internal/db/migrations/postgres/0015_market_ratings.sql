CREATE TABLE IF NOT EXISTS kp_market_ratings (
  id VARCHAR(64) PRIMARY KEY,
  kind VARCHAR(16) NOT NULL,
  target_id VARCHAR(128) NOT NULL,
  user_id VARCHAR(64) NOT NULL,
  score INTEGER NOT NULL,
  created_at VARCHAR(32) NOT NULL,
  UNIQUE (kind, target_id, user_id)
);
