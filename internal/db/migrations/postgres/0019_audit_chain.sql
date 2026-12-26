-- tamper-evident audit log (hash chain)
ALTER TABLE kp_audit ADD COLUMN prev_hash TEXT;
ALTER TABLE kp_audit ADD COLUMN entry_hash TEXT;
