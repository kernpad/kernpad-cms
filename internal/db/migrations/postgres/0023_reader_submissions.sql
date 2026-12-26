-- 0023: reader submissions
CREATE TABLE IF NOT EXISTS kp_reader_submissions (
  id TEXT PRIMARY KEY,
  reader_id TEXT NOT NULL,
  reader_email TEXT NOT NULL DEFAULT '',
  reader_name TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  content_raw TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  note TEXT NOT NULL DEFAULT '',
  content_id TEXT NOT NULL DEFAULT '',
  reviewed_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_reader_submissions_status ON kp_reader_submissions(status, created_at);
