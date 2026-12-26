-- 0002: security hardening (2FA, API tokens, webhooks). PostgreSQL has no
-- FTS5; search falls back to kp_search_index + LIKE (ILIKE in the query layer).

CREATE TABLE IF NOT EXISTS kp_api_token (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES kp_users(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    prefix       TEXT NOT NULL DEFAULT '',
    scopes       TEXT NOT NULL DEFAULT '*',
    last_used_at TEXT,
    expires_at   TEXT,
    created_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_api_token_user ON kp_api_token(user_id);

CREATE TABLE IF NOT EXISTS kp_login_challenge (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES kp_users(id) ON DELETE CASCADE,
    attempts   INTEGER NOT NULL DEFAULT 0,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_login_challenge_user ON kp_login_challenge(user_id);

CREATE TABLE IF NOT EXISTS kp_totp_recovery (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES kp_users(id) ON DELETE CASCADE,
    code_hash  TEXT NOT NULL UNIQUE,
    used_at    TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_totp_recovery_user ON kp_totp_recovery(user_id);

CREATE TABLE IF NOT EXISTS kp_webhook (
    id         TEXT PRIMARY KEY,
    url        TEXT NOT NULL,
    secret     TEXT NOT NULL DEFAULT '',
    events     TEXT NOT NULL DEFAULT '',
    active     INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS kp_webhook_delivery (
    id            TEXT PRIMARY KEY,
    webhook_id    TEXT NOT NULL REFERENCES kp_webhook(id) ON DELETE CASCADE,
    event         TEXT NOT NULL,
    payload       TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'pending',
    attempts      INTEGER NOT NULL DEFAULT 0,
    response_code INTEGER NOT NULL DEFAULT 0,
    last_error    TEXT NOT NULL DEFAULT '',
    next_retry_at TEXT,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_delivery_webhook ON kp_webhook_delivery(webhook_id, created_at);
CREATE INDEX IF NOT EXISTS idx_delivery_retry ON kp_webhook_delivery(status, next_retry_at);
