-- tamper-evident audit log (hash chain)
ALTER TABLE kp_audit ADD COLUMN prev_hash TEXT;
ALTER TABLE kp_audit ADD COLUMN entry_hash TEXT;
CREATE INDEX IF NOT EXISTS idx_audit_created ON kp_audit(created_at);
