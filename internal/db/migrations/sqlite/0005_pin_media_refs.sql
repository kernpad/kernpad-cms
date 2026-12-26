-- 0005: pin/feature flags + media reference tracking
ALTER TABLE kp_content ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0;
ALTER TABLE kp_content ADD COLUMN featured INTEGER NOT NULL DEFAULT 0;
CREATE INDEX idx_content_pinned ON kp_content(status, pinned, featured);

CREATE TABLE kp_media_refs (
    media_id   TEXT NOT NULL,
    content_id TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (media_id, content_id)
);
CREATE INDEX idx_media_refs_media ON kp_media_refs(media_id);
CREATE INDEX idx_media_refs_content ON kp_media_refs(content_id);
