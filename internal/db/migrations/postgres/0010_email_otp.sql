CREATE TABLE IF NOT EXISTS kp_email_otp (
    id         TEXT NOT NULL PRIMARY KEY,
    code_hash  TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);
