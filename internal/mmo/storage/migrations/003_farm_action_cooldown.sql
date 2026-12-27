-- MMO-only action recovery metadata. Existing farms have no cooldown.
-- Keep offline/V12 snapshot bytes and revision unchanged by migration.
ALTER TABLE farms ADD COLUMN next_action_not_before TIMESTAMPTZ
    CHECK (next_action_not_before IS NULL OR isfinite(next_action_not_before));
