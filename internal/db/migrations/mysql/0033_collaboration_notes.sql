CREATE TABLE IF NOT EXISTS kp_content_notes (
  id VARCHAR(40) PRIMARY KEY,
  content_id VARCHAR(40) NOT NULL,
  user_id VARCHAR(40) NOT NULL,
  author VARCHAR(120) NOT NULL,
  body TEXT NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  KEY idx_content_notes_content (content_id, created_at)
);
