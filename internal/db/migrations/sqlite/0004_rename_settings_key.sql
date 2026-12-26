-- 0004: rename kp_settings.key to name.
-- "key" is a reserved word in MySQL and would force per-backend quoting; using
-- "name" keeps every query shared across SQLite/MySQL/PostgreSQL.

ALTER TABLE kp_settings RENAME COLUMN key TO name;
