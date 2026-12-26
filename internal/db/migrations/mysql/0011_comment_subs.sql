CREATE TABLE IF NOT EXISTS kp_comment_subs (
  id VARCHAR(64) PRIMARY KEY,
  content_id VARCHAR(64) NOT NULL,
  email VARCHAR(191) NOT NULL,
  token VARCHAR(128) NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  UNIQUE KEY ux_comment_subs (content_id, email),
  UNIQUE KEY ux_comment_subs_token (token)
);
