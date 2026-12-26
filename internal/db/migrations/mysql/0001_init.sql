-- Kernpad v1.0 initial schema (MySQL 8.0+).
-- Timestamps are RFC3339 UTC strings stored in VARCHAR(40); ids are ULIDs.
-- MySQL has no partial unique indexes, so (type, slug) uniqueness for live
-- content is enforced by the application (store.CreateContent/UpdateContent).

CREATE TABLE kp_users (
    id              VARCHAR(64) PRIMARY KEY,
    username        VARCHAR(64) NOT NULL UNIQUE,
    email           VARCHAR(191) NOT NULL DEFAULT '',
    password_hash   VARCHAR(255) NOT NULL,
    display_name    VARCHAR(128) NOT NULL DEFAULT '',
    role            VARCHAR(32) NOT NULL DEFAULT 'subscriber',
    status          VARCHAR(32) NOT NULL DEFAULT 'active',
    avatar_media_id VARCHAR(64),
    totp_secret     VARCHAR(64) NOT NULL DEFAULT '',
    bio             TEXT,
    created_at      VARCHAR(40) NOT NULL,
    updated_at      VARCHAR(40) NOT NULL,
    last_login_at   VARCHAR(40),
    KEY idx_users_role (role)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_sessions (
    id           VARCHAR(64) PRIMARY KEY,
    user_id      VARCHAR(64) NOT NULL,
    token_hash   VARCHAR(128) NOT NULL UNIQUE,
    csrf_token   VARCHAR(64) NOT NULL,
    ip           VARCHAR(64) NOT NULL DEFAULT '',
    user_agent   TEXT,
    created_at   VARCHAR(40) NOT NULL,
    last_seen_at VARCHAR(40) NOT NULL,
    expires_at   VARCHAR(40) NOT NULL,
    KEY idx_sessions_user (user_id),
    KEY idx_sessions_expires (expires_at),
    CONSTRAINT fk_sessions_user FOREIGN KEY (user_id) REFERENCES kp_users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_content (
    id              VARCHAR(64) PRIMARY KEY,
    type            VARCHAR(16) NOT NULL,
    slug            VARCHAR(191) NOT NULL,
    title           VARCHAR(255) NOT NULL,
    excerpt         TEXT,
    content_raw     MEDIUMTEXT,
    content_html    MEDIUMTEXT,
    status          VARCHAR(20) NOT NULL DEFAULT 'draft',
    version         INT NOT NULL DEFAULT 1,
    author_id       VARCHAR(64) NOT NULL,
    parent_id       VARCHAR(64),
    sort_order      INT NOT NULL DEFAULT 0,
    template        VARCHAR(64) NOT NULL DEFAULT '',
    cover_media_id  VARCHAR(64),
    seo_title       VARCHAR(255) NOT NULL DEFAULT '',
    seo_description VARCHAR(255) NOT NULL DEFAULT '',
    canonical_url   VARCHAR(255) NOT NULL DEFAULT '',
    scheduled_at    VARCHAR(40),
    published_at    VARCHAR(40),
    created_at      VARCHAR(40) NOT NULL,
    updated_at      VARCHAR(40) NOT NULL,
    deleted_at      VARCHAR(40),
    KEY idx_content_live_slug (type, slug),
    KEY idx_content_status (status, updated_at),
    KEY idx_content_author (author_id),
    KEY idx_content_parent (parent_id),
    CONSTRAINT fk_content_author FOREIGN KEY (author_id) REFERENCES kp_users(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_revisions (
    id             VARCHAR(64) PRIMARY KEY,
    content_id     VARCHAR(64) NOT NULL,
    version        INT NOT NULL,
    title          VARCHAR(255) NOT NULL,
    content_raw    MEDIUMTEXT,
    content_html   MEDIUMTEXT,
    author_id      VARCHAR(64) NOT NULL,
    change_summary VARCHAR(255) NOT NULL DEFAULT '',
    created_at     VARCHAR(40) NOT NULL,
    KEY idx_revisions_content (content_id, version),
    CONSTRAINT fk_revisions_content FOREIGN KEY (content_id) REFERENCES kp_content(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_slug_history (
    id         BIGINT AUTO_INCREMENT PRIMARY KEY,
    content_id VARCHAR(64) NOT NULL,
    type       VARCHAR(16) NOT NULL,
    old_slug   VARCHAR(191) NOT NULL,
    new_slug   VARCHAR(191) NOT NULL,
    created_at VARCHAR(40) NOT NULL,
    KEY idx_slug_history_old (type, old_slug)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_taxonomy (
    id          VARCHAR(64) PRIMARY KEY,
    kind        VARCHAR(16) NOT NULL,
    name        VARCHAR(128) NOT NULL,
    slug        VARCHAR(191) NOT NULL,
    parent_id   VARCHAR(64),
    description TEXT,
    sort_order  INT NOT NULL DEFAULT 0,
    created_at  VARCHAR(40) NOT NULL,
    UNIQUE KEY uq_taxonomy_kind_slug (kind, slug)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_content_taxonomy (
    content_id  VARCHAR(64) NOT NULL,
    taxonomy_id VARCHAR(64) NOT NULL,
    PRIMARY KEY (content_id, taxonomy_id),
    KEY idx_ct_taxonomy (taxonomy_id),
    CONSTRAINT fk_ct_content FOREIGN KEY (content_id) REFERENCES kp_content(id) ON DELETE CASCADE,
    CONSTRAINT fk_ct_taxonomy FOREIGN KEY (taxonomy_id) REFERENCES kp_taxonomy(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_media (
    id         VARCHAR(64) PRIMARY KEY,
    name       VARCHAR(255) NOT NULL,
    path       VARCHAR(512) NOT NULL,
    mime       VARCHAR(128) NOT NULL,
    size       BIGINT NOT NULL,
    width      INT NOT NULL DEFAULT 0,
    height     INT NOT NULL DEFAULT 0,
    sha256     VARCHAR(64) NOT NULL,
    alt        VARCHAR(255) NOT NULL DEFAULT '',
    created_by VARCHAR(64),
    created_at VARCHAR(40) NOT NULL,
    KEY idx_media_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_settings (
    name       VARCHAR(191) PRIMARY KEY,
    value      TEXT,
    updated_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_audit (
    id          VARCHAR(64) PRIMARY KEY,
    user_id     VARCHAR(64),
    username    VARCHAR(64) NOT NULL DEFAULT '',
    action      VARCHAR(64) NOT NULL,
    object_type VARCHAR(32) NOT NULL DEFAULT '',
    object_id   VARCHAR(64) NOT NULL DEFAULT '',
    detail      TEXT,
    ip          VARCHAR(64) NOT NULL DEFAULT '',
    ua          TEXT,
    created_at  VARCHAR(40) NOT NULL,
    KEY idx_audit_created (created_at),
    KEY idx_audit_action (action)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_jobs (
    id         VARCHAR(64) PRIMARY KEY,
    kind       VARCHAR(64) NOT NULL,
    payload    MEDIUMTEXT,
    status     VARCHAR(20) NOT NULL DEFAULT 'pending',
    run_at     VARCHAR(40) NOT NULL,
    attempts   INT NOT NULL DEFAULT 0,
    last_error TEXT,
    created_at VARCHAR(40) NOT NULL,
    updated_at VARCHAR(40) NOT NULL,
    KEY idx_jobs_due (status, run_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_plugins (
    id           VARCHAR(64) PRIMARY KEY,
    name         VARCHAR(128) NOT NULL,
    version      VARCHAR(32) NOT NULL,
    manifest     MEDIUMTEXT,
    dir          VARCHAR(512) NOT NULL DEFAULT '',
    enabled      INT NOT NULL DEFAULT 0,
    status       VARCHAR(32) NOT NULL DEFAULT 'installed',
    signature    TEXT,
    checksum     VARCHAR(128) NOT NULL DEFAULT '',
    last_error   TEXT,
    installed_at VARCHAR(40) NOT NULL,
    updated_at   VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_login_attempts (
    id         BIGINT AUTO_INCREMENT PRIMARY KEY,
    ip         VARCHAR(64) NOT NULL,
    username   VARCHAR(64) NOT NULL DEFAULT '',
    success    INT NOT NULL DEFAULT 0,
    created_at VARCHAR(40) NOT NULL,
    KEY idx_login_attempts (ip, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_comments (
    id         VARCHAR(64) PRIMARY KEY,
    content_id VARCHAR(64) NOT NULL,
    parent_id  VARCHAR(64),
    author     VARCHAR(128) NOT NULL,
    email      VARCHAR(191) NOT NULL DEFAULT '',
    body       TEXT NOT NULL,
    status     VARCHAR(20) NOT NULL DEFAULT 'pending',
    ip         VARCHAR(64) NOT NULL DEFAULT '',
    ua         TEXT,
    created_at VARCHAR(40) NOT NULL,
    KEY idx_comments_content (content_id, status, created_at),
    CONSTRAINT fk_comments_content FOREIGN KEY (content_id) REFERENCES kp_content(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kp_search_index (
    content_id VARCHAR(64) PRIMARY KEY,
    type       VARCHAR(16) NOT NULL,
    tokens     MEDIUMTEXT,
    CONSTRAINT fk_search_content FOREIGN KEY (content_id) REFERENCES kp_content(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
