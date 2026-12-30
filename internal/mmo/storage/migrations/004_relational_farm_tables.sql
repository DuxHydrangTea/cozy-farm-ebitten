-- Relational 3-table farm storage:
--   1. farms: authoritative metadata, typed hot scalar columns, and compact core JSON
--      (with Fields and Objects stripped out when storage_format = 1).
--   2. farm_tiles: typed per-cell plot rows updated directly from domain dirty sets.
--   3. farm_objects: typed per-slot object rows (including pen herd/hive/processing meta)
--      updated directly from domain dirty sets without full-snapshot JSON diffing.
ALTER TABLE farms
    ADD COLUMN storage_format SMALLINT NOT NULL DEFAULT 0
        CHECK (storage_format IN (0, 1)),
    ADD COLUMN player_x DOUBLE PRECISION NOT NULL DEFAULT 0
        CHECK (player_x > '-Infinity'::DOUBLE PRECISION AND player_x < 'Infinity'::DOUBLE PRECISION),
    ADD COLUMN player_y DOUBLE PRECISION NOT NULL DEFAULT 0
        CHECK (player_y > '-Infinity'::DOUBLE PRECISION AND player_y < 'Infinity'::DOUBLE PRECISION),
    ADD COLUMN coins BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN wood BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN harvest BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN can_water BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN can_level BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN next_animal BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN minutes BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN phase BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN remaining BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN weather_seed BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN total_xp BIGINT NOT NULL DEFAULT 0
        CHECK (total_xp >= 0),
    ADD COLUMN core_sha256 BYTEA
        CHECK (core_sha256 IS NULL OR octet_length(core_sha256) = 32),
    ADD COLUMN cached_json_size INTEGER
        CHECK (cached_json_size IS NULL OR cached_json_size BETWEEN 1 AND 16777216),
    ADD COLUMN cached_json_digest BYTEA
        CHECK (cached_json_digest IS NULL OR octet_length(cached_json_digest) = 32);

CREATE TABLE farm_tiles (
    farm_id UUID NOT NULL REFERENCES farms(farm_id) ON DELETE CASCADE,
    cell_id INTEGER NOT NULL CHECK (cell_id >= 0 AND cell_id < 25600),
    crop_id SMALLINT NOT NULL CHECK (crop_id >= 0),
    planted BOOLEAN NOT NULL,
    bare BOOLEAN NOT NULL,
    orchard_picked BOOLEAN NOT NULL DEFAULT FALSE,
    first_realtime_growth_minute BIGINT NOT NULL DEFAULT 0,
    moist DOUBLE PRECISION NOT NULL
        CHECK (moist >= 0 AND moist <= 100),
    growth DOUBLE PRECISION NOT NULL
        CHECK (growth >= 0 AND growth <= 1),
    PRIMARY KEY (farm_id, cell_id)
);

CREATE TABLE farm_objects (
    farm_id UUID NOT NULL REFERENCES farms(farm_id) ON DELETE CASCADE,
    slot_index INTEGER NOT NULL CHECK (slot_index >= 0 AND slot_index < 25600),
    kind SMALLINT NOT NULL CHECK (kind >= 0),
    foot_row SMALLINT NOT NULL CHECK (foot_row >= 0 AND foot_row < 128),
    foot_col SMALLINT NOT NULL CHECK (foot_col >= 0 AND foot_col < 200),
    sub_row SMALLINT NOT NULL CHECK (sub_row >= 0 AND sub_row < 4),
    sub_col SMALLINT NOT NULL CHECK (sub_col >= 0 AND sub_col < 4),
    stored BIGINT NOT NULL DEFAULT 0,
    work BIGINT NOT NULL DEFAULT 0,
    level BIGINT NOT NULL DEFAULT 0,
    feed BIGINT NOT NULL DEFAULT 0,
    legacy_goods BIGINT NOT NULL DEFAULT 0,
    chop_damage BIGINT NOT NULL DEFAULT 0,
    realtime_work_due_minute BIGINT NOT NULL DEFAULT 0,
    warehouse_id NUMERIC(20, 0) NOT NULL DEFAULT 0 CHECK (warehouse_id >= 0),
    warehouse_level BIGINT NOT NULL DEFAULT 0,
    type_id TEXT NOT NULL DEFAULT '',
    meta BYTEA CHECK (meta IS NULL OR octet_length(meta) BETWEEN 2 AND 1048576),
    PRIMARY KEY (farm_id, slot_index)
);

CREATE INDEX farm_command_receipts_created_at_idx ON farm_command_receipts (created_at);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);
