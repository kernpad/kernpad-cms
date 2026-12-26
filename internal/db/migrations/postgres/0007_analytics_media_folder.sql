-- v2.2: 站点访问统计与媒体文件夹
CREATE TABLE IF NOT EXISTS kp_stats_daily (
    day     TEXT NOT NULL,
    target  TEXT NOT NULL,
    views   BIGINT NOT NULL DEFAULT 0,
    uniques BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (day, target)
);

CREATE TABLE IF NOT EXISTS kp_stats_visitors (
    day     TEXT NOT NULL,
    visitor TEXT NOT NULL,
    target  TEXT NOT NULL,
    PRIMARY KEY (day, visitor, target)
);

CREATE TABLE IF NOT EXISTS kp_stats_refs (
    day   TEXT NOT NULL,
    host  TEXT NOT NULL,
    views BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (day, host)
);

ALTER TABLE kp_media ADD COLUMN IF NOT EXISTS folder TEXT NOT NULL DEFAULT '';
