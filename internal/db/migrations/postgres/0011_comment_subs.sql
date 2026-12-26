CREATE TABLE IF NOT EXISTS kp_comment_subs (
  id TEXT PRIMARY KEY,
  content_id TEXT NOT NULL,
  email TEXT NOT NULL,
  token TEXT NOT NULL UNIQUE,
  created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_comment_subs ON kp_comment_subs(content_id, email);