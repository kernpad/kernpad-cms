-- 0003: password reset tokens for the email based recovery flow.

CREATE TABLE IF NOT EXISTS kp_password_reset (
    id         VARCHAR(64) PRIMARY KEY,
    user_id    VARCHAR(64) NOT NULL,
    token_hash VARCHAR(128) NOT NULL UNIQUE,
    expires_at VARCHAR(40) NOT NULL,
    used_at    VARCHAR(40),
    created_at VARCHAR(40) NOT NULL,
    KEY idx_password_reset_user (user_id),
    CONSTRAINT fk_password_reset_user FOREIGN KEY (user_id) REFERENCES kp_users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
