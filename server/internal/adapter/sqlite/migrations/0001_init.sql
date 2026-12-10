-- Times are Unix milliseconds. Everything here is metadata: file bytes live in Discord.

CREATE TABLE users (
    id           TEXT PRIMARY KEY,
    username     TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    avatar_url   TEXT NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL
);

CREATE TABLE user_guilds (
    user_id        TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    guild_id       TEXT NOT NULL,
    name           TEXT NOT NULL,
    icon_url       TEXT NOT NULL DEFAULT '',
    can_manage     INTEGER NOT NULL,
    approx_members INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, guild_id)
);

CREATE TABLE sessions (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
);

CREATE TABLE guilds (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    icon_url     TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL,
    category_id  TEXT NOT NULL DEFAULT '',
    connected_by TEXT NOT NULL,
    created_at   INTEGER NOT NULL
);

CREATE TABLE channels (
    id       TEXT PRIMARY KEY,
    guild_id TEXT NOT NULL REFERENCES guilds(id) ON DELETE CASCADE,
    name     TEXT NOT NULL,
    role     TEXT NOT NULL,
    position INTEGER NOT NULL
);

CREATE TABLE nodes (
    id          TEXT PRIMARY KEY,
    guild_id    TEXT NOT NULL REFERENCES guilds(id),
    owner_id    TEXT NOT NULL REFERENCES users(id),
    parent_id   TEXT REFERENCES nodes(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    kind        TEXT NOT NULL,
    size        INTEGER NOT NULL DEFAULT 0,
    chunk_count INTEGER NOT NULL DEFAULT 0,
    mime        TEXT NOT NULL DEFAULT '',
    wrapped_key BLOB,
    damaged     INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    trashed_at  INTEGER
);
-- Live siblings have unique names; each user has one root per guild.
CREATE UNIQUE INDEX nodes_live_name ON nodes(parent_id, name) WHERE trashed_at IS NULL AND parent_id IS NOT NULL;
CREATE UNIQUE INDEX nodes_root ON nodes(guild_id, owner_id) WHERE parent_id IS NULL;
CREATE INDEX nodes_parent ON nodes(parent_id);
CREATE INDEX nodes_owner_updated ON nodes(guild_id, owner_id, updated_at);

CREATE TABLE chunks (
    node_id    TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    idx        INTEGER NOT NULL,
    size       INTEGER NOT NULL,
    channel_id TEXT NOT NULL,
    message_id TEXT NOT NULL,
    missing    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (node_id, idx)
);

CREATE TABLE shares (
    token      TEXT PRIMARY KEY,
    node_id    TEXT NOT NULL UNIQUE REFERENCES nodes(id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL
);

-- Chunk messages waiting for the janitor to delete them from Discord.
CREATE TABLE gc_queue (
    channel_id  TEXT NOT NULL,
    message_id  TEXT NOT NULL,
    enqueued_at INTEGER NOT NULL,
    attempts    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (channel_id, message_id)
);

CREATE TABLE backups (
    guild_id         TEXT PRIMARY KEY,
    index_message_id TEXT NOT NULL,
    sha256           TEXT NOT NULL,
    created_at       INTEGER NOT NULL
);
