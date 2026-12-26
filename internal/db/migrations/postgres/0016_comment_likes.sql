CREATE TABLE IF NOT EXISTS kp_comment_likes (
  comment_id TEXT NOT NULL,
  ip_hash    TEXT NOT NULL,
  created_at TIMESTAMP NOT NULL,
  PRIMARY KEY (comment_id, ip_hash)
);
