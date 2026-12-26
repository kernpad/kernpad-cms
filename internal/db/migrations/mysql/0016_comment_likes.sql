CREATE TABLE IF NOT EXISTS kp_comment_likes (
  comment_id VARCHAR(26) NOT NULL,
  ip_hash    VARCHAR(64) NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (comment_id, ip_hash)
);
