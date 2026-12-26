CREATE TABLE IF NOT EXISTS kp_reviews (
    content_id   VARCHAR(191) PRIMARY KEY,
    requested_by VARCHAR(191) NOT NULL DEFAULT '',
    requested_at VARCHAR(40) NOT NULL DEFAULT '',
    note         LONGTEXT NOT NULL,
    INDEX idx_reviews_requested (requested_at)
);
