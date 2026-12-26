-- 0002: security hardening (2FA, API tokens, webhooks). MySQL has no FTS5,
-- so search falls back to kp_search_index + LIKE.

CREATE TABLE IF NOT EXISTS kp_api_token (
    id           VARCHAR(64) PRIMARY KEY,
    user_id      VARCHAR(64) NOT NULL,
    name         VARCHAR(128) NOT NULL,
    token_hash   VARCHAR(128) NOT NULL UNIQUE,
    prefix       VARCHAR(32) NOT NULL DEFAULT '',
    scopes       VARCHAR(255) NOT NULL DEFAULT '*',
    last_used_at VARCHAR(40),
    expires_at   VARCHAR(40),
    created_at   VARCHAR(40) NOT NULL,
    KEY idx_api_token_user (user_id),
    CONSTRAINT fk_api_token_user FOREIGN KEY (user_id) REFERENCES kp_users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS kp_login_challenge (
    id         VARCHAR(64) PRIMARY KEY,
    user_id    VARCHAR(64) NOT NULL,
    attempts   INT NOT NULL DEFAULT 0,
    expires_at VARCHAR(40) NOT NULL,
    created_at VARCHAR(40) NOT NULL,
    KEY idx_login_challenge_user (user_id),
    CONSTRAINT fk_login_challenge_user FOREIGN KEY (user_id) REFERENCES kp_users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS kp_totp_recovery (
    id         VARCHAR(64) PRIMARY KEY,
    user_id    VARCHAR(64) NOT NULL,
    code_hash  VARCHAR(128) NOT NULL UNIQUE,
    used_at    VARCHAR(40),
    created_at VARCHAR(40) NOT NULL,
    KEY idx_totp_recovery_user (user_id),
    CONSTRAINT fk_totp_recovery_user FOREIGN KEY (user_id) REFERENCES kp_users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS kp_webhook (
    id         VARCHAR(64) PRIMARY KEY,
    url        VARCHAR(1024) NOT NULL,
    secret     VARCHAR(255) NOT NULL DEFAULT '',
    events     VARCHAR(255) NOT NULL DEFAULT '',
    active     INT NOT NULL DEFAULT 1,
    created_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS kp_webhook_delivery (
    id            VARCHAR(64) PRIMARY KEY,
    webhook_id    VARCHAR(64) NOT NULL,
    event         VARCHAR(64) NOT NULL,
    payload       MEDIUMTEXT,
    status        VARCHAR(20) NOT NULL DEFAULT 'pending',
    attempts      INT NOT NULL DEFAULT 0,
    response_code INT NOT NULL DEFAULT 0,
    last_error    TEXT,
    next_retry_at VARCHAR(40),
    created_at    VARCHAR(40) NOT NULL,
    updated_at    VARCHAR(40) NOT NULL,
    KEY idx_delivery_webhook (webhook_id, created_at),
    KEY idx_delivery_retry (status, next_retry_at),
    CONSTRAINT fk_delivery_webhook FOREIGN KEY (webhook_id) REFERENCES kp_webhook(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
