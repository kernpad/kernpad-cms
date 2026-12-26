-- 0026: distributed locks for multi-instance workers
CREATE TABLE IF NOT EXISTS kp_locks (
  name VARCHAR(128) PRIMARY KEY,
  owner VARCHAR(128) NOT NULL DEFAULT '',
  expires_at VARCHAR(40) NOT NULL DEFAULT ''
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
