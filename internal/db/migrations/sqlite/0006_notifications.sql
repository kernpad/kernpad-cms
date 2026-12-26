-- 0006: in-app notifications (admin bell)
CREATE TABLE kp_notifications (
    id         TEXT NOT NULL PRIMARY KEY,
    user_id    TEXT NOT NULL,
    kind       TEXT NOT NULL DEFAULT '',
    title      TEXT NOT NULL DEFAULT '',
    body       TEXT NOT NULL DEFAULT '',
    link       TEXT NOT NULL DEFAULT '',
    read_at    TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX idx_notifications_user ON kp_notifications(user_id, read_at, created_at);
