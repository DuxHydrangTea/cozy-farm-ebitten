-- Cozy Farm MMO initial schema. PostgreSQL 17.
-- All instants are timestamptz; application returns UTC values.
-- Password hashes and refresh digests are opaque authentication material.
CREATE TABLE accounts (
    account_id UUID PRIMARY KEY,
    username TEXT NOT NULL UNIQUE
        CHECK (octet_length(username) BETWEEN 1 AND 64),
    username_norm TEXT NOT NULL UNIQUE
        CHECK (octet_length(username_norm) BETWEEN 1 AND 64),
    password_hash TEXT NOT NULL
        CHECK (octet_length(password_hash) BETWEEN 1 AND 4096),
    created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE sessions (
    session_id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(account_id),
    refresh_digest BYTEA NOT NULL UNIQUE
        CHECK (octet_length(refresh_digest) = 32),
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL CHECK (expires_at > created_at),
    revoked_at TIMESTAMPTZ CHECK (revoked_at IS NULL OR revoked_at >= created_at)
);

CREATE INDEX sessions_account_id_idx ON sessions (account_id);

CREATE TABLE farms (
    farm_id UUID PRIMARY KEY,
    owner_id UUID NOT NULL UNIQUE REFERENCES accounts(account_id),
    schema_version INTEGER NOT NULL CHECK (schema_version > 0),
    revision BIGINT NOT NULL CHECK (revision >= 0),
    last_simulated_at TIMESTAMPTZ NOT NULL,
    snapshot BYTEA NOT NULL
        CHECK (octet_length(snapshot) BETWEEN 1 AND 16777216)
);

CREATE TABLE farm_command_receipts (
    farm_id UUID NOT NULL REFERENCES farms(farm_id),
    request_id TEXT NOT NULL CHECK (octet_length(request_id) BETWEEN 1 AND 128),
    request_hash BYTEA NOT NULL CHECK (octet_length(request_hash) = 32),
    base_revision BIGINT NOT NULL CHECK (base_revision >= 0),
    result_revision BIGINT NOT NULL CHECK (result_revision > 0),
    response BYTEA NOT NULL CHECK (octet_length(response) BETWEEN 1 AND 16777216),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (farm_id, request_id),
    CHECK (result_revision::NUMERIC = base_revision::NUMERIC + 1)
);
