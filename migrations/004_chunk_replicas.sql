CREATE TABLE IF NOT EXISTS chunk_replicas (
    digest TEXT NOT NULL REFERENCES chunks(digest) ON DELETE CASCADE,
    node_id TEXT NOT NULL,
    verified_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (digest, node_id)
);
CREATE INDEX IF NOT EXISTS chunk_replicas_node_idx ON chunk_replicas(node_id);
