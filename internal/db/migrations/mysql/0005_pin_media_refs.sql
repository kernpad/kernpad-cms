-- 0005: pin/feature flags + media reference tracking
ALTER TABLE kp_content
    ADD COLUMN pinned TINYINT NOT NULL DEFAULT 0,
    ADD COLUMN featured TINYINT NOT NULL DEFAULT 0;
CREATE INDEX idx_content_pinned ON kp_content(status, pinned, featured);

CREATE TABLE kp_media_refs (
    media_id   VARCHAR(32) NOT NULL,
    content_id VARCHAR(32) NOT NULL,
    created_at VARCHAR(40) NOT NULL,
    PRIMARY KEY (media_id, content_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
CREATE INDEX idx_media_refs_media ON kp_media_refs(media_id);
CREATE INDEX idx_media_refs_content ON kp_media_refs(content_id);
