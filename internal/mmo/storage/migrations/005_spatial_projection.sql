-- Hybrid codec candidate, with both benchmark chunk sizes. Historical 004
-- remains unchanged; codec 1 farms remain readable with the matching codec.
ALTER TABLE farm_projections DROP CONSTRAINT farm_projections_codec_version_check;
ALTER TABLE farm_projections ADD CONSTRAINT farm_projections_codec_version_check CHECK(codec_version IN (1,2));
ALTER TABLE farm_projections ADD COLUMN map_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN map_digest TEXT NOT NULL DEFAULT '',
    ADD COLUMN chunk_size INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN object_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE farm_projections ADD CONSTRAINT farm_projection_spatial_metadata CHECK (
    (codec_version=1 AND map_id='' AND map_digest='' AND chunk_size=0 AND object_count=0) OR
    (codec_version=2 AND map_id='river-v12' AND map_digest ~ '^[0-9a-f]{64}$' AND chunk_size IN (16,32) AND object_count BETWEEN 3 AND 25600));
ALTER TABLE farm_storage_migrations DROP CONSTRAINT farm_storage_migrations_codec_version_check;
ALTER TABLE farm_storage_migrations ADD CONSTRAINT farm_storage_migrations_codec_version_check CHECK(codec_version IN (1,2));
ALTER TABLE farm_storage_migrations ADD COLUMN target_map_id TEXT NOT NULL DEFAULT '', ADD COLUMN target_map_digest TEXT NOT NULL DEFAULT '', ADD COLUMN target_chunk_size INTEGER NOT NULL DEFAULT 0;
ALTER TABLE farm_storage_migrations ADD CONSTRAINT farm_migration_target_codec CHECK (
    (codec_version=1 AND target_map_id='' AND target_map_digest='' AND target_chunk_size=0) OR
    (codec_version=2 AND target_map_id='river-v12' AND target_map_digest ~ '^[0-9a-f]{64}$' AND target_chunk_size IN (16,32)));
CREATE TABLE farm_chunks (
    farm_id UUID NOT NULL REFERENCES farm_projections(farm_id),
    chunk_y INTEGER NOT NULL CHECK(chunk_y BETWEEN 0 AND 7),
    chunk_x INTEGER NOT NULL CHECK(chunk_x BETWEEN 0 AND 12),
    data BYTEA NOT NULL CHECK(octet_length(data) BETWEEN 1 AND 16777216),
    PRIMARY KEY(farm_id,chunk_y,chunk_x)
);
CREATE TABLE farm_entities (
    farm_id UUID NOT NULL REFERENCES farm_projections(farm_id),
    entity_order INTEGER NOT NULL CHECK(entity_order BETWEEN 0 AND 25599),
    kind TEXT NOT NULL CHECK(kind='river_object'),
    entity_id TEXT NOT NULL CHECK(entity_id=entity_order::text),
    data BYTEA NOT NULL CHECK(octet_length(data) BETWEEN 1 AND 16777216),
    PRIMARY KEY(farm_id,entity_order)
);
-- Storage-local ordered overrides, not invented gameplay entity IDs. Codec
-- validates actual dimensions, sparse/base ownership and tombstones before
-- cutover and after reconstruction; SQL bounds are defense in depth.
CREATE OR REPLACE FUNCTION guard_storage_generation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.storage_schema_version=2 AND NEW.storage_schema_version<>2 THEN
   RAISE EXCEPTION 'V2 cannot revert to stale V1' USING ERRCODE='55000';
 END IF;
 IF OLD.storage_schema_version=1 AND NEW.storage_schema_version=2 THEN
   IF NEW.owner_id IS DISTINCT FROM OLD.owner_id OR NEW.farm_id IS DISTINCT FROM OLD.farm_id OR NEW.revision IS DISTINCT FROM OLD.revision OR NEW.schema_version IS DISTINCT FROM OLD.schema_version OR NEW.last_simulated_at IS DISTINCT FROM OLD.last_simulated_at OR NEW.next_action_not_before IS DISTINCT FROM OLD.next_action_not_before THEN
     RAISE EXCEPTION 'storage cutover changed authoritative metadata' USING ERRCODE='55000';
   END IF;
   IF NOT EXISTS (SELECT 1 FROM farm_storage_migrations m JOIN farm_projections p ON p.farm_id=m.farm_id AND p.codec_version=m.codec_version AND p.map_id=m.target_map_id AND p.map_digest=m.target_map_digest AND p.chunk_size=m.target_chunk_size WHERE m.farm_id=OLD.farm_id AND m.owner_id=OLD.owner_id AND m.source_schema_version=OLD.schema_version AND m.source_revision=OLD.revision AND m.source_last_simulated_at=OLD.last_simulated_at AND m.source_next_action_not_before IS NOT DISTINCT FROM OLD.next_action_not_before AND m.source_snapshot=OLD.snapshot)
      OR NOT EXISTS (SELECT 1 FROM player_wallets w WHERE w.account_id=OLD.owner_id AND w.currency_id=1)
      OR (SELECT count(*) FROM inventory_containers c WHERE c.account_id=OLD.owner_id) <> 3 THEN
     RAISE EXCEPTION 'missing exact V1 migration backup or projection' USING ERRCODE='55000';
   END IF;
 END IF;
 RETURN NEW;
END; $$;
