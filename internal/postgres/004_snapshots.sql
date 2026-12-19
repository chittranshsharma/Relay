CREATE TABLE snapshot_cursors (
    tenant_id text NOT NULL CHECK (tenant_id ~ '^[A-Za-z0-9_-]{1,64}$'),
    snapshot_id text NOT NULL CHECK (snapshot_id ~ '^[A-Za-z0-9_-]{1,64}$'),
    digest text NOT NULL CHECK (digest ~ '^[a-f0-9]{64}$'),
    total integer NOT NULL CHECK (total >= 0),
    position integer NOT NULL DEFAULT 0 CHECK (position BETWEEN 0 AND total),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id, snapshot_id)
);
