ALTER TABLE chunks ADD COLUMN IF NOT EXISTS unreferenced_at TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS upload_sessions (
    id TEXT PRIMARY KEY,
    bucket TEXT NOT NULL REFERENCES buckets(name) ON DELETE CASCADE,
    object_key TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS upload_session_chunks (
    session_id TEXT NOT NULL REFERENCES upload_sessions(id) ON DELETE CASCADE,
    ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
    digest TEXT NOT NULL REFERENCES chunks(digest),
    chunk_size BIGINT NOT NULL CHECK (chunk_size >= 0),
    verified BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (session_id, ordinal)
);
CREATE INDEX IF NOT EXISTS upload_session_chunks_digest_idx ON upload_session_chunks(digest);
