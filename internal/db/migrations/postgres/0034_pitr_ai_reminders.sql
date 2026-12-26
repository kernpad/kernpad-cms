CREATE TABLE IF NOT EXISTS kp_ai_prompts (
  id VARCHAR(64) PRIMARY KEY,
  name VARCHAR(160) NOT NULL,
  scene VARCHAR(40) NOT NULL DEFAULT '',
  system_prompt TEXT NOT NULL DEFAULT '',
  user_prompt TEXT NOT NULL DEFAULT '',
  builtin INTEGER NOT NULL DEFAULT 0,
  updated_at VARCHAR(40) NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS kp_ai_usage (
  id VARCHAR(64) PRIMARY KEY,
  created_at VARCHAR(40) NOT NULL,
  user_id VARCHAR(64) NOT NULL DEFAULT '',
  action VARCHAR(40) NOT NULL DEFAULT '',
  model VARCHAR(160) NOT NULL DEFAULT '',
  prompt_tokens INTEGER NOT NULL DEFAULT 0,
  completion_tokens INTEGER NOT NULL DEFAULT 0,
  cost_micros BIGINT NOT NULL DEFAULT 0,
  source VARCHAR(40) NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_ai_usage_created ON kp_ai_usage(created_at);
CREATE TABLE IF NOT EXISTS kp_reader_reminders (
  reader_id VARCHAR(64) PRIMARY KEY,
  plan_expires_at VARCHAR(40) NOT NULL DEFAULT '',
  sent_at VARCHAR(40) NOT NULL DEFAULT ''
);
