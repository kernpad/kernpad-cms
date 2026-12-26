CREATE TABLE IF NOT EXISTS kp_link_checks (
  id VARCHAR(40) PRIMARY KEY,
  url VARCHAR(1024) NOT NULL,
  status INT NOT NULL DEFAULT 0,
  ok TINYINT NOT NULL DEFAULT 0,
  err VARCHAR(512) NOT NULL DEFAULT '',
  checked_at VARCHAR(32) NOT NULL
);
CREATE INDEX ix_link_checks_time ON kp_link_checks(checked_at);

ALTER TABLE kp_comments ADD COLUMN image_url VARCHAR(255) NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS kp_webauthn_credentials (
  id VARCHAR(40) PRIMARY KEY,
  user_id VARCHAR(40) NOT NULL,
  cred_id VARCHAR(255) NOT NULL UNIQUE,
  public_key LONGTEXT NOT NULL,
  sign_count BIGINT NOT NULL DEFAULT 0,
  transports VARCHAR(128) NOT NULL DEFAULT '',
  aaguid VARCHAR(64) NOT NULL DEFAULT '',
  name VARCHAR(128) NOT NULL DEFAULT '',
  created_at VARCHAR(32) NOT NULL,
  last_used_at VARCHAR(32)
);
CREATE INDEX ix_webauthn_user ON kp_webauthn_credentials(user_id);
