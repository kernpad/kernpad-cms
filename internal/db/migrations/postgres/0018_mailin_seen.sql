CREATE TABLE IF NOT EXISTS kp_mailin_seen (
  message_id TEXT NOT NULL PRIMARY KEY,
  created_at TIMESTAMP NOT NULL
);
