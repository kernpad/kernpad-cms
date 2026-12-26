-- 0024: market center, push subscriptions
CREATE TABLE IF NOT EXISTS kp_market_entries (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL DEFAULT 'plugin',
  name TEXT NOT NULL DEFAULT '',
  version TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  author TEXT NOT NULL DEFAULT '',
  package_url TEXT NOT NULL DEFAULT '',
  file TEXT NOT NULL DEFAULT '',
  sha256 TEXT NOT NULL DEFAULT '',
  downloads INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'active',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_market_entries_kind ON kp_market_entries(kind, status);
CREATE TABLE IF NOT EXISTS kp_market_reports (
  id TEXT PRIMARY KEY,
  entry_id TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL DEFAULT '',
  contact TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'open',
  created_at TEXT NOT NULL,
  resolved_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS kp_push_subscriptions (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL DEFAULT '',
  endpoint TEXT NOT NULL DEFAULT '',
  p256dh TEXT NOT NULL DEFAULT '',
  auth TEXT NOT NULL DEFAULT '',
  user_agent TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_push_subs_user ON kp_push_subscriptions(user_id);
