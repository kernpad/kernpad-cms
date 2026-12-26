-- 0023: reader submissions
CREATE TABLE IF NOT EXISTS kp_reader_submissions (
  id VARCHAR(64) PRIMARY KEY,
  reader_id VARCHAR(64) NOT NULL,
  reader_email VARCHAR(191) NOT NULL DEFAULT '',
  reader_name VARCHAR(191) NOT NULL DEFAULT '',
  title VARCHAR(255) NOT NULL,
  content_raw MEDIUMTEXT NOT NULL,
  status VARCHAR(32) NOT NULL DEFAULT 'pending',
  note VARCHAR(500) NOT NULL DEFAULT '',
  content_id VARCHAR(64) NOT NULL DEFAULT '',
  reviewed_by VARCHAR(64) NOT NULL DEFAULT '',
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  KEY idx_reader_submissions_status (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
