-- 0003: password reset tokens for the email based recovery flow.

CREATE TABLE IF NOT EXISTS kp_password_reset (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES kp_users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TEXT NOT NULL,
    used_at    TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_password_reset_user ON kp_password_reset(user_id);
