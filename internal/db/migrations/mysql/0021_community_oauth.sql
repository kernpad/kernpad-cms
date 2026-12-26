-- final feature pack
ALTER TABLE kp_content ADD COLUMN access VARCHAR(32) NOT NULL DEFAULT 'public';
ALTER TABLE kp_content ADD COLUMN custom_type VARCHAR(191) NOT NULL DEFAULT '';
ALTER TABLE kp_content ADD COLUMN custom_fields MEDIUMTEXT;

CREATE TABLE IF NOT EXISTS kp_oauth_identities (
  id VARCHAR(64) PRIMARY KEY,
  user_id VARCHAR(64) NOT NULL,
  provider VARCHAR(64) NOT NULL,
  subject VARCHAR(191) NOT NULL,
  email VARCHAR(191) NOT NULL DEFAULT '',
  created_at VARCHAR(40) NOT NULL,
  UNIQUE KEY uq_oauth_provider_subject (provider, subject),
  KEY ix_oauth_identities_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS kp_oauth_states (
  state VARCHAR(128) PRIMARY KEY,
  provider VARCHAR(64) NOT NULL,
  bind_user_id VARCHAR(64) NOT NULL DEFAULT '',
  next VARCHAR(255) NOT NULL DEFAULT '/admin',
  expires_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS kp_magic_links (
  id VARCHAR(64) PRIMARY KEY,
  user_id VARCHAR(64) NOT NULL,
  email VARCHAR(191) NOT NULL,
  token_hash VARCHAR(128) NOT NULL UNIQUE,
  expires_at VARCHAR(40) NOT NULL,
  used_at VARCHAR(40),
  created_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS kp_readers (
  id VARCHAR(64) PRIMARY KEY,
  email VARCHAR(191) NOT NULL UNIQUE,
  name VARCHAR(191) NOT NULL DEFAULT '',
  password_hash VARCHAR(255) NOT NULL,
  plan VARCHAR(32) NOT NULL DEFAULT 'free',
  plan_expires_at VARCHAR(40),
  status VARCHAR(32) NOT NULL DEFAULT 'active',
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS kp_reader_sessions (
  id VARCHAR(64) PRIMARY KEY,
  reader_id VARCHAR(64) NOT NULL,
  token_hash VARCHAR(128) NOT NULL UNIQUE,
  expires_at VARCHAR(40) NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  KEY ix_reader_sessions_reader (reader_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS kp_newsletter_subs (
  id VARCHAR(64) PRIMARY KEY,
  email VARCHAR(191) NOT NULL UNIQUE,
  status VARCHAR(32) NOT NULL DEFAULT 'pending',
  token VARCHAR(128) NOT NULL UNIQUE,
  created_at VARCHAR(40) NOT NULL,
  confirmed_at VARCHAR(40),
  bounced_at VARCHAR(40)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS kp_content_types (
  id VARCHAR(64) PRIMARY KEY,
  slug VARCHAR(191) NOT NULL UNIQUE,
  name VARCHAR(191) NOT NULL,
  fields_json MEDIUMTEXT,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS kp_forms (
  id VARCHAR(64) PRIMARY KEY,
  slug VARCHAR(191) NOT NULL UNIQUE,
  name VARCHAR(191) NOT NULL,
  fields_json MEDIUMTEXT,
  success_text TEXT,
  notify_email VARCHAR(191) NOT NULL DEFAULT '',
  redirect_url VARCHAR(255) NOT NULL DEFAULT '',
  enabled INT NOT NULL DEFAULT 1,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS kp_form_submissions (
  id VARCHAR(64) PRIMARY KEY,
  form_id VARCHAR(64) NOT NULL,
  data_json MEDIUMTEXT,
  ip VARCHAR(64) NOT NULL DEFAULT '',
  user_agent TEXT,
  created_at VARCHAR(40) NOT NULL,
  read_at VARCHAR(40),
  KEY ix_form_submissions_form (form_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS kp_content_locks (
  content_id VARCHAR(64) PRIMARY KEY,
  user_id VARCHAR(64) NOT NULL,
  user_name VARCHAR(191) NOT NULL DEFAULT '',
  expires_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS kp_webmentions (
  id VARCHAR(64) PRIMARY KEY,
  source TEXT NOT NULL,
  target TEXT NOT NULL,
  content_id VARCHAR(64) NOT NULL DEFAULT '',
  author_name VARCHAR(191) NOT NULL DEFAULT '',
  excerpt TEXT,
  status VARCHAR(32) NOT NULL DEFAULT 'accepted',
  created_at VARCHAR(40) NOT NULL,
  KEY ix_webmentions_content (content_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
