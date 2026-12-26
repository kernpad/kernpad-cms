-- Kernpad v1.0 initial schema (SQLite).
-- All timestamps are stored as RFC3339 UTC strings. All ids are ULIDs (26 chars).

CREATE TABLE kp_users (
    id              TEXT PRIMARY KEY,
    username        TEXT NOT NULL UNIQUE,
    email           TEXT NOT NULL DEFAULT '',
    password_hash   TEXT NOT NULL,
    display_name    TEXT NOT NULL DEFAULT '',
    role            TEXT NOT NULL DEFAULT 'subscriber',
    status          TEXT NOT NULL DEFAULT 'active',
    avatar_media_id TEXT,
    totp_secret     TEXT NOT NULL DEFAULT '',
    bio             TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    last_login_at   TEXT
);
CREATE INDEX idx_users_role ON kp_users(role);

CREATE TABLE kp_sessions (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES kp_users(id) ON DELETE CASCADE,
    token_hash   TEXT NOT NULL UNIQUE,
    csrf_token   TEXT NOT NULL,
    ip           TEXT NOT NULL DEFAULT '',
    user_agent   TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    expires_at   TEXT NOT NULL
);
CREATE INDEX idx_sessions_user ON kp_sessions(user_id);
CREATE INDEX idx_sessions_expires ON kp_sessions(expires_at);

CREATE TABLE kp_content (
    id              TEXT PRIMARY KEY,
    type            TEXT NOT NULL CHECK (type IN ('post', 'page')),
    slug            TEXT NOT NULL,
    title           TEXT NOT NULL,
    excerpt         TEXT NOT NULL DEFAULT '',
    content_raw     TEXT NOT NULL DEFAULT '',
    content_html    TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'draft'
                    CHECK (status IN ('draft', 'scheduled', 'published', 'archived', 'trash')),
    version         INTEGER NOT NULL DEFAULT 1,
    author_id       TEXT NOT NULL REFERENCES kp_users(id),
    parent_id       TEXT,
    sort_order      INTEGER NOT NULL DEFAULT 0,
    template        TEXT NOT NULL DEFAULT '',
    cover_media_id  TEXT,
    seo_title       TEXT NOT NULL DEFAULT '',
    seo_description TEXT NOT NULL DEFAULT '',
    canonical_url   TEXT NOT NULL DEFAULT '',
    scheduled_at    TEXT,
    published_at    TEXT,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    deleted_at      TEXT
);
CREATE UNIQUE INDEX uq_content_slug ON kp_content(type, slug) WHERE deleted_at IS NULL;
CREATE INDEX idx_content_status ON kp_content(status, updated_at);
CREATE INDEX idx_content_author ON kp_content(author_id);
CREATE INDEX idx_content_parent ON kp_content(parent_id);

CREATE TABLE kp_revisions (
    id             TEXT PRIMARY KEY,
    content_id     TEXT NOT NULL REFERENCES kp_content(id) ON DELETE CASCADE,
    version        INTEGER NOT NULL,
    title          TEXT NOT NULL,
    content_raw    TEXT NOT NULL,
    content_html    TEXT NOT NULL,
    author_id      TEXT NOT NULL,
    change_summary TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL
);
CREATE INDEX idx_revisions_content ON kp_revisions(content_id, version DESC);

CREATE TABLE kp_slug_history (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    content_id TEXT NOT NULL,
    type       TEXT NOT NULL,
    old_slug   TEXT NOT NULL,
    new_slug   TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX idx_slug_history_old ON kp_slug_history(type, old_slug);

CREATE TABLE kp_taxonomy (
    id          TEXT PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('category', 'tag', 'series')),
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL,
    parent_id   TEXT,
    description TEXT NOT NULL DEFAULT '',
    sort_order  INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL
);
CREATE UNIQUE INDEX uq_taxonomy_kind_slug ON kp_taxonomy(kind, slug);

CREATE TABLE kp_content_taxonomy (
    content_id  TEXT NOT NULL REFERENCES kp_content(id) ON DELETE CASCADE,
    taxonomy_id TEXT NOT NULL REFERENCES kp_taxonomy(id) ON DELETE CASCADE,
    PRIMARY KEY (content_id, taxonomy_id)
);
CREATE INDEX idx_ct_taxonomy ON kp_content_taxonomy(taxonomy_id);

CREATE TABLE kp_media (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    path       TEXT NOT NULL,
    mime       TEXT NOT NULL,
    size       INTEGER NOT NULL,
    width      INTEGER NOT NULL DEFAULT 0,
    height     INTEGER NOT NULL DEFAULT 0,
    sha256     TEXT NOT NULL,
    alt        TEXT NOT NULL DEFAULT '',
    created_by TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX idx_media_created ON kp_media(created_at DESC);

CREATE TABLE kp_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE kp_audit (
    id          TEXT PRIMARY KEY,
    user_id     TEXT,
    username    TEXT NOT NULL DEFAULT '',
    action      TEXT NOT NULL,
    object_type TEXT NOT NULL DEFAULT '',
    object_id   TEXT NOT NULL DEFAULT '',
    detail      TEXT NOT NULL DEFAULT '',
    ip          TEXT NOT NULL DEFAULT '',
    ua          TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
);
CREATE INDEX idx_audit_created ON kp_audit(created_at DESC);
CREATE INDEX idx_audit_action ON kp_audit(action);

CREATE TABLE kp_jobs (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    payload    TEXT NOT NULL DEFAULT '{}',
    status     TEXT NOT NULL DEFAULT 'pending'
               CHECK (status IN ('pending', 'running', 'done', 'failed')),
    run_at     TEXT NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_jobs_due ON kp_jobs(status, run_at);

CREATE TABLE kp_plugins (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    version     TEXT NOT NULL,
    manifest    TEXT NOT NULL,
    dir         TEXT NOT NULL DEFAULT '',
    enabled     INTEGER NOT NULL DEFAULT 0,
    status      TEXT NOT NULL DEFAULT 'installed',
    signature   TEXT NOT NULL DEFAULT '',
    checksum    TEXT NOT NULL DEFAULT '',
    last_error  TEXT NOT NULL DEFAULT '',
    installed_at TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE TABLE kp_login_attempts (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    ip         TEXT NOT NULL,
    username   TEXT NOT NULL DEFAULT '',
    success    INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);
CREATE INDEX idx_login_attempts ON kp_login_attempts(ip, created_at);

CREATE TABLE kp_comments (
    id         TEXT PRIMARY KEY,
    content_id TEXT NOT NULL REFERENCES kp_content(id) ON DELETE CASCADE,
    parent_id  TEXT,
    author     TEXT NOT NULL,
    email      TEXT NOT NULL DEFAULT '',
    body       TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'pending'
               CHECK (status IN ('pending', 'approved', 'spam', 'trash')),
    ip         TEXT NOT NULL DEFAULT '',
    ua         TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX idx_comments_content ON kp_comments(content_id, status, created_at);

CREATE TABLE kp_search_index (
    content_id TEXT PRIMARY KEY REFERENCES kp_content(id) ON DELETE CASCADE,
    type       TEXT NOT NULL,
    tokens     TEXT NOT NULL
);
