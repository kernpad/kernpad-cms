CREATE INDEX IF NOT EXISTS ix_kp_content_search ON kp_content USING gin (to_tsvector('simple', coalesce(title,'') || ' ' || coalesce(excerpt,'') || ' ' || coalesce(content_raw,'')));
