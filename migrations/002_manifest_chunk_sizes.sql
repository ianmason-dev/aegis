ALTER TABLE object_chunks
    ADD COLUMN IF NOT EXISTS chunk_size BIGINT NOT NULL DEFAULT 0 CHECK (chunk_size >= 0);
