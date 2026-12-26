-- 0026: distributed locks for multi-instance workers
CREATE TABLE IF NOT EXISTS kp_locks (
  name TEXT PRIMARY KEY,
  owner TEXT NOT NULL DEFAULT '',
  expires_at TEXT NOT NULL DEFAULT ''
);
