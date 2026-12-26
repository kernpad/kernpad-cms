-- 0031: market payouts ledger
CREATE TABLE IF NOT EXISTS kp_market_payouts (
  id VARCHAR(64) PRIMARY KEY,
  entry_id VARCHAR(64) NOT NULL,
  publisher_id VARCHAR(64),
  period VARCHAR(32) NOT NULL,
  gross_cents INT NOT NULL DEFAULT 0,
  fee_cents INT NOT NULL DEFAULT 0,
  net_cents INT NOT NULL DEFAULT 0,
  currency VARCHAR(8) NOT NULL DEFAULT 'CNY',
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  note TEXT,
  created_at VARCHAR(32) NOT NULL,
  updated_at VARCHAR(32) NOT NULL,
  settled_at VARCHAR(32) NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_kp_market_payouts_entry ON kp_market_payouts(entry_id, created_at);
CREATE INDEX IF NOT EXISTS idx_kp_market_payouts_status ON kp_market_payouts(status);
