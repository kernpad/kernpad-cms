CREATE TABLE IF NOT EXISTS kp_email_otp (
    id         VARCHAR(64) NOT NULL PRIMARY KEY,
    code_hash  VARCHAR(255) NOT NULL,
    expires_at VARCHAR(40) NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    created_at VARCHAR(40) NOT NULL
);
