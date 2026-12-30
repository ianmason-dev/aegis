CREATE TABLE IF NOT EXISTS buckets (
    name TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS objects (
    bucket TEXT NOT NULL REFERENCES buckets(name) ON DELETE CASCADE,
    object_key TEXT NOT NULL,
    digest TEXT NOT NULL,
    size BIGINT NOT NULL CHECK (size >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (bucket, object_key)
);
CREATE TABLE IF NOT EXISTS chunks (
    digest TEXT PRIMARY KEY CHECK (digest ~ '^[a-f0-9]{64}$'),
    size BIGINT NOT NULL CHECK (size >= 0)
);
CREATE TABLE IF NOT EXISTS object_chunks (
    bucket TEXT NOT NULL,
    object_key TEXT NOT NULL,
    ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
    digest TEXT NOT NULL REFERENCES chunks(digest),
    PRIMARY KEY (bucket, object_key, ordinal),
    FOREIGN KEY (bucket, object_key) REFERENCES objects(bucket, object_key) ON DELETE CASCADE
);
