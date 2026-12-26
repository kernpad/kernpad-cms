-- final feature pack
ALTER TABLE kp_content ADD COLUMN access TEXT NOT NULL DEFAULT 'public';
ALTER TABLE kp_content ADD COLUMN custom_type TEXT NOT NULL DEFAULT '';
ALTER TABLE kp_content ADD COLUMN custom_fields TEXT NOT NULL DEFAULT '{}';

CREATE TABLE IF NOT EXISTS kp_oauth_identities (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  provider TEXT NOT NULL,
  subject TEXT NOT NULL,
  email TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  UNIQUE(provider, subject)
);
CREATE INDEX IF NOT EXISTS ix_oauth_identities_user ON kp_oauth_identities(user_id);

CREATE TABLE IF NOT EXISTS kp_oauth_states (
  state TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  bind_user_id TEXT NOT NULL DEFAULT '',
  next TEXT NOT NULL DEFAULT '/admin',
  expires_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS kp_magic_links (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  email TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  expires_at TEXT NOT NULL,
  used_at TEXT,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS kp_readers (
  id TEXT PRIMARY KEY,
  email TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL DEFAULT '',
  password_hash TEXT NOT NULL,
  plan TEXT NOT NULL DEFAULT 'free',
  plan_expires_at TEXT,
  status TEXT NOT NULL DEFAULT 'active',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS kp_reader_sessions (
  id TEXT PRIMARY KEY,
  reader_id TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_reader_sessions_reader ON kp_reader_sessions(reader_id);

CREATE TABLE IF NOT EXISTS kp_newsletter_subs (
  id TEXT PRIMARY KEY,
  email TEXT NOT NULL UNIQUE,
  status TEXT NOT NULL DEFAULT 'pending',
  token TEXT NOT NULL UNIQUE,
  created_at TEXT NOT NULL,
  confirmed_at TEXT,
  bounced_at TEXT
);

CREATE TABLE IF NOT EXISTS kp_content_types (
  id TEXT PRIMARY KEY,
  slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  fields_json TEXT NOT NULL DEFAULT '[]',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS kp_forms (
  id TEXT PRIMARY KEY,
  slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  fields_json TEXT NOT NULL DEFAULT '[]',
  success_text TEXT NOT NULL DEFAULT '',
  notify_email TEXT NOT NULL DEFAULT '',
  redirect_url TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS kp_form_submissions (
  id TEXT PRIMARY KEY,
  form_id TEXT NOT NULL,
  data_json TEXT NOT NULL DEFAULT '{}',
  ip TEXT NOT NULL DEFAULT '',
  user_agent TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  read_at TEXT
);
CREATE INDEX IF NOT EXISTS ix_form_submissions_form ON kp_form_submissions(form_id);

CREATE TABLE IF NOT EXISTS kp_content_locks (
  content_id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  user_name TEXT NOT NULL DEFAULT '',
  expires_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS kp_webmentions (
  id TEXT PRIMARY KEY,
  source TEXT NOT NULL,
  target TEXT NOT NULL,
  content_id TEXT NOT NULL DEFAULT '',
  author_name TEXT NOT NULL DEFAULT '',
  excerpt TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'accepted',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_webmentions_content ON kp_webmentions(content_id);
