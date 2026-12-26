CREATE TABLE IF NOT EXISTS kp_reviews (
    content_id   TEXT PRIMARY KEY,
    requested_by TEXT NOT NULL DEFAULT '',
    requested_at TEXT NOT NULL DEFAULT '',
    note         TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_reviews_requested ON kp_reviews(requested_at);
