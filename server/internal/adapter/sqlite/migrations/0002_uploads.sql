-- Resumable uploads. A session's chunks are already in Discord; completing it
-- turns the session into a file node with the same ID.
CREATE TABLE uploads (
    id          TEXT PRIMARY KEY,
    guild_id    TEXT NOT NULL REFERENCES guilds(id),
    owner_id    TEXT NOT NULL REFERENCES users(id),
    parent_id   TEXT NOT NULL,
    name        TEXT NOT NULL,
    size        INTEGER NOT NULL,
    chunk_size  INTEGER NOT NULL,
    chunk_count INTEGER NOT NULL,
    wrapped_key BLOB NOT NULL,
    created_at  INTEGER NOT NULL
);

CREATE TABLE upload_chunks (
    upload_id  TEXT NOT NULL REFERENCES uploads(id) ON DELETE CASCADE,
    idx        INTEGER NOT NULL,
    size       INTEGER NOT NULL,
    channel_id TEXT NOT NULL,
    message_id TEXT NOT NULL,
    PRIMARY KEY (upload_id, idx)
);

-- Sessions now store a SHA-256 of the cookie value, so plaintext session IDs
-- from before this migration can never match again.
DELETE FROM sessions;
