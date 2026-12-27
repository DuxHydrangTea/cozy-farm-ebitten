-- Operator-only seed import receipt. Immutable source and resulting snapshot
-- digests support retry without ever replacing a registered account or farm.
CREATE TABLE seed_imports (
    import_id TEXT PRIMARY KEY CHECK (octet_length(import_id) BETWEEN 1 AND 128),
    username_norm TEXT NOT NULL REFERENCES accounts(username_norm)
        CHECK (octet_length(username_norm) BETWEEN 1 AND 64),
    farm_name TEXT NOT NULL CHECK (octet_length(farm_name) BETWEEN 1 AND 128),
    account_id UUID NOT NULL UNIQUE REFERENCES accounts(account_id),
    farm_id UUID NOT NULL UNIQUE REFERENCES farms(farm_id),
    source_version INTEGER NOT NULL CHECK (source_version BETWEEN 1 AND 12),
    source_sha256 BYTEA NOT NULL CHECK (octet_length(source_sha256) = 32),
    snapshot_sha256 BYTEA NOT NULL CHECK (octet_length(snapshot_sha256) = 32),
    imported_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
