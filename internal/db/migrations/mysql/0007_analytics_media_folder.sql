-- v2.2: 站点访问统计与媒体文件夹
CREATE TABLE IF NOT EXISTS kp_stats_daily (
    day     VARCHAR(16) NOT NULL,
    target  VARCHAR(64) NOT NULL,
    views   BIGINT NOT NULL DEFAULT 0,
    uniques BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (day, target)
);

CREATE TABLE IF NOT EXISTS kp_stats_visitors (
    day     VARCHAR(16) NOT NULL,
    visitor VARCHAR(64) NOT NULL,
    target  VARCHAR(64) NOT NULL,
    PRIMARY KEY (day, visitor, target)
);

CREATE TABLE IF NOT EXISTS kp_stats_refs (
    day   VARCHAR(16) NOT NULL,
    host  VARCHAR(191) NOT NULL,
    views BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (day, host)
);

ALTER TABLE kp_media ADD COLUMN folder VARCHAR(191) NOT NULL DEFAULT '';
