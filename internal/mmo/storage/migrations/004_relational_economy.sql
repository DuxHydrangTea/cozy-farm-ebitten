-- V2 economy-only candidate; schema install never moves a farm to layout 2.
-- Layout 1 remains the default for registration and imports. No dual writes.
ALTER TABLE farms ADD COLUMN storage_schema_version SMALLINT NOT NULL DEFAULT 1
    CHECK (storage_schema_version IN (1,2));
ALTER TABLE farms ADD CONSTRAINT farms_owner_pair_unique UNIQUE(farm_id,owner_id);
ALTER TABLE farms ALTER COLUMN snapshot DROP NOT NULL;
ALTER TABLE farms ADD CONSTRAINT farms_storage_snapshot_mode CHECK (
    (storage_schema_version=1 AND snapshot IS NOT NULL) OR
    (storage_schema_version=2 AND snapshot IS NULL));

CREATE TABLE player_wallets (
    account_id UUID NOT NULL REFERENCES farms(owner_id),
    currency_id SMALLINT NOT NULL CHECK(currency_id=1),
    balance BIGINT NOT NULL CHECK(balance BETWEEN 0 AND 2147483647),
    PRIMARY KEY(account_id,currency_id)
);
CREATE TABLE inventory_containers (
    container_id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES farms(owner_id),
    kind TEXT NOT NULL CHECK(kind IN ('bag','shipping','warehouse')),
    presence SMALLINT NOT NULL CHECK(presence BETWEEN 0 AND 2),
    -- Zero keys are legacy map presence only, never quantity-bearing rows.
    zero_ids JSONB NOT NULL CHECK(jsonb_typeof(zero_ids)='array'),
    CHECK ((kind='warehouse' OR presence=2) AND
           (presence=2 OR zero_ids='[]'::jsonb) AND
           (kind<>'warehouse' OR zero_ids='[]'::jsonb)),
    UNIQUE(account_id,kind), UNIQUE(container_id,account_id)
);
CREATE TABLE inventory_items (
    container_id UUID NOT NULL REFERENCES inventory_containers(container_id),
    item_id INTEGER NOT NULL CHECK(item_id BETWEEN 0 AND 27 OR item_id BETWEEN 32 AND 59 OR item_id BETWEEN 64 AND 82),
    quantity BIGINT NOT NULL CHECK(quantity BETWEEN 1 AND 2147483647),
    PRIMARY KEY(container_id,item_id)
);
CREATE TABLE farm_projections (
    farm_id UUID PRIMARY KEY REFERENCES farms(farm_id),
    codec_version INTEGER NOT NULL CHECK(codec_version=1),
    aux BYTEA NOT NULL CHECK(octet_length(aux) BETWEEN 1 AND 16777216)
);
CREATE TABLE farm_storage_migrations (
    farm_id UUID PRIMARY KEY,
    owner_id UUID NOT NULL,
    source_schema_version INTEGER NOT NULL CHECK(source_schema_version=12),
    source_revision BIGINT NOT NULL CHECK(source_revision>=0),
    source_last_simulated_at TIMESTAMPTZ NOT NULL CHECK(isfinite(source_last_simulated_at)),
    source_next_action_not_before TIMESTAMPTZ CHECK(source_next_action_not_before IS NULL OR isfinite(source_next_action_not_before)),
    source_snapshot BYTEA NOT NULL CHECK(octet_length(source_snapshot) BETWEEN 1 AND 16777216),
    source_sha256 BYTEA NOT NULL CHECK(octet_length(source_sha256)=32 AND source_sha256=pg_catalog.sha256(source_snapshot)),
    target_storage_schema_version SMALLINT NOT NULL CHECK(target_storage_schema_version=2),
    codec_version INTEGER NOT NULL CHECK(codec_version=1),
    migrated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP CHECK(isfinite(migrated_at)),
    FOREIGN KEY(farm_id,owner_id) REFERENCES farms(farm_id,owner_id)
);
CREATE TABLE economy_ledger (
    farm_id UUID NOT NULL,
    account_id UUID NOT NULL,
    request_id TEXT NOT NULL CHECK(octet_length(request_id) BETWEEN 1 AND 128),
    line_no INTEGER NOT NULL CHECK(line_no>=0),
    delta BIGINT NOT NULL CHECK(delta BETWEEN -2147483647 AND 2147483647 AND delta<>0),
    resulting_quantity BIGINT NOT NULL CHECK(resulting_quantity BETWEEN 0 AND 2147483647),
    currency_id SMALLINT CHECK(currency_id=1),
    container_id UUID,
    item_id INTEGER CHECK(item_id BETWEEN 0 AND 27 OR item_id BETWEEN 32 AND 59 OR item_id BETWEEN 64 AND 82),
    source_key TEXT NOT NULL CHECK(octet_length(source_key) BETWEEN 1 AND 128),
    sink_key TEXT NOT NULL CHECK(octet_length(sink_key) BETWEEN 1 AND 128),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP CHECK(isfinite(occurred_at)),
    PRIMARY KEY(farm_id,request_id,line_no),
    FOREIGN KEY(farm_id,account_id) REFERENCES farms(farm_id,owner_id),
    FOREIGN KEY(farm_id,request_id) REFERENCES farm_command_receipts(farm_id,request_id) DEFERRABLE INITIALLY DEFERRED,
    FOREIGN KEY(account_id,currency_id) REFERENCES player_wallets(account_id,currency_id),
    FOREIGN KEY(container_id,account_id) REFERENCES inventory_containers(container_id,account_id),
    CHECK ((currency_id IS NOT NULL AND container_id IS NULL AND item_id IS NULL) OR
           (currency_id IS NULL AND container_id IS NOT NULL AND item_id IS NOT NULL))
);
CREATE FUNCTION reject_storage_audit_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'immutable storage audit row' USING ERRCODE='55000'; END; $$;
CREATE TRIGGER farm_storage_migrations_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON farm_storage_migrations FOR EACH STATEMENT EXECUTE FUNCTION reject_storage_audit_mutation();
CREATE TRIGGER economy_ledger_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON economy_ledger FOR EACH STATEMENT EXECUTE FUNCTION reject_storage_audit_mutation();

-- A one-way cutover requires an exact source backup and the complete phase-one
-- row set before changing the marker. Go additionally reconstructs/validates
-- the entire V12 canonical state inside the same transaction.
CREATE FUNCTION guard_storage_generation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.storage_schema_version=2 AND NEW.storage_schema_version<>2 THEN
   RAISE EXCEPTION 'V2 cannot revert to stale V1' USING ERRCODE='55000';
 END IF;
 IF OLD.storage_schema_version=1 AND NEW.storage_schema_version=2 THEN
   IF NEW.owner_id IS DISTINCT FROM OLD.owner_id OR NEW.farm_id IS DISTINCT FROM OLD.farm_id OR NEW.revision IS DISTINCT FROM OLD.revision OR NEW.schema_version IS DISTINCT FROM OLD.schema_version OR NEW.last_simulated_at IS DISTINCT FROM OLD.last_simulated_at OR NEW.next_action_not_before IS DISTINCT FROM OLD.next_action_not_before THEN
     RAISE EXCEPTION 'storage cutover changed authoritative metadata' USING ERRCODE='55000';
   END IF;
   IF NOT EXISTS (SELECT 1 FROM farm_storage_migrations m WHERE m.farm_id=OLD.farm_id AND m.owner_id=OLD.owner_id AND m.source_schema_version=OLD.schema_version AND m.source_revision=OLD.revision AND m.source_last_simulated_at=OLD.last_simulated_at AND m.source_next_action_not_before IS NOT DISTINCT FROM OLD.next_action_not_before AND m.source_snapshot=OLD.snapshot)
      OR NOT EXISTS (SELECT 1 FROM farm_projections p WHERE p.farm_id=OLD.farm_id AND p.codec_version=1)
      OR NOT EXISTS (SELECT 1 FROM player_wallets w WHERE w.account_id=OLD.owner_id AND w.currency_id=1)
      OR (SELECT count(*) FROM inventory_containers c WHERE c.account_id=OLD.owner_id) <> 3 THEN
     RAISE EXCEPTION 'missing exact V1 migration backup or projection' USING ERRCODE='55000';
   END IF;
 END IF;
 RETURN NEW;
END; $$;
CREATE TRIGGER farms_storage_generation_guard BEFORE UPDATE OF storage_schema_version ON farms FOR EACH ROW EXECUTE FUNCTION guard_storage_generation();
CREATE FUNCTION require_migrated_farm() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (SELECT 1 FROM farms f WHERE f.farm_id=NEW.farm_id AND f.owner_id=NEW.owner_id AND f.storage_schema_version=2) THEN
   RAISE EXCEPTION 'migration receipt without completed generation flip' USING ERRCODE='55000';
 END IF;
 RETURN NEW;
END; $$;
CREATE CONSTRAINT TRIGGER farm_migration_receipt_requires_flip AFTER INSERT ON farm_storage_migrations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION require_migrated_farm();
