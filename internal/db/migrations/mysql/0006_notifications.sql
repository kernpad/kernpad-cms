-- 0006: in-app notifications (admin bell)
CREATE TABLE kp_notifications (
    id         VARCHAR(32) NOT NULL PRIMARY KEY,
    user_id    VARCHAR(32) NOT NULL,
    kind       VARCHAR(40) NOT NULL DEFAULT '',
    title      VARCHAR(200) NOT NULL DEFAULT '',
    body       TEXT NOT NULL,
    link       VARCHAR(300) NOT NULL DEFAULT '',
    read_at    VARCHAR(40) NULL,
    created_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE INDEX idx_notifications_user ON kp_notifications(user_id, read_at, created_at);
