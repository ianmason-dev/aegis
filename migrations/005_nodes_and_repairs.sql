CREATE TABLE IF NOT EXISTS storage_nodes (
    node_id TEXT PRIMARY KEY,
    status TEXT NOT NULL CHECK (status IN ('unknown','healthy','suspect','unavailable','recovering')),
    checked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_success_at TIMESTAMPTZ,
    last_error TEXT
);

CREATE TABLE IF NOT EXISTS repair_tasks (
    digest TEXT PRIMARY KEY REFERENCES chunks(digest) ON DELETE CASCADE,
    state TEXT NOT NULL CHECK (state IN ('pending','running','complete')),
    attempts INTEGER NOT NULL DEFAULT 0,
    last_error TEXT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
