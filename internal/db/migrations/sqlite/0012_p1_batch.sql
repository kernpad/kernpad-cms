-- P1 batch: link checker, comment images, passkeys.
CREATE TABLE IF NOT EXISTS kp_link_checks (
  id TEXT PRIMARY KEY,
  url TEXT NOT NULL,
  status INTEGER NOT NULL DEFAULT 0,
  ok INTEGER NOT NULL DEFAULT 0,
  err TEXT NOT NULL DEFAULT '',
  checked_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_link_checks_time ON kp_link_checks(checked_at);

ALTER TABLE kp_comments ADD COLUMN image_url TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS kp_webauthn_credentials (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  cred_id TEXT NOT NULL UNIQUE,
  public_key TEXT NOT NULL,
  sign_count INTEGER NOT NULL DEFAULT 0,
  transports TEXT NOT NULL DEFAULT '',
  aaguid TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  last_used_at TEXT
);
CREATE INDEX IF NOT EXISTS ix_webauthn_user ON kp_webauthn_credentials(user_id);
