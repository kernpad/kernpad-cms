CREATE TABLE IF NOT EXISTS kp_passkeys (
  id VARCHAR(26) PRIMARY KEY,
  user_id VARCHAR(26) NOT NULL,
  name VARCHAR(120) NOT NULL DEFAULT '',
  credential_json LONGTEXT NOT NULL,
  created_at VARCHAR(32) NOT NULL,
  last_used_at VARCHAR(32) NULL
);
CREATE INDEX idx_kp_passkeys_user ON kp_passkeys(user_id);
