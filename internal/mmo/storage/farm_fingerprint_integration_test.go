package storage

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"
	"time"
)

// Optional disposable schema witness using the existing isolated test helper.
func TestPostgresIntegrationOwnedFarmFingerprint(t *testing.T) {
	ctx, db, _ := postgresIntegrationDB(t)
	p := New(db)
	if e := p.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	at := time.Now().UTC().Truncate(time.Microsecond)
	raw := []byte(`{"version":12,"fishing":{"seed":18446744073709550001}}`)
	snap := integrationSnapshot(integrationOwner, integrationFarm, at, raw)
	if e := p.CreateAccountAndFarm(ctx, integrationAccount(integrationOwner, "fingerprint_test", at), snap); e != nil {
		t.Fatal(e)
	}
	v, e := p.GetOwnedFarmFingerprint(ctx, integrationOwner, integrationFarm)
	if e != nil || v.Digest != sha256.Sum256(raw) || v.Size != len(raw) || v.OwnerID != integrationOwner || v.FarmID != integrationFarm || v.SchemaVersion != 12 || v.Revision != 0 || !v.LastSimulatedAt.Equal(at) {
		t.Fatal("metadata", e)
	}
	if _, e = p.GetOwnedFarmFingerprint(ctx, integrationOtherOwner, integrationFarm); !errors.Is(e, ErrForbidden) {
		t.Fatal("foreign digest", e)
	}
	changed := bytes.Replace(raw, []byte("50001"), []byte("50002"), 1)
	if _, e = db.ExecContext(ctx, "UPDATE farms SET snapshot=$1 WHERE farm_id=$2", changed, integrationFarm); e != nil {
		t.Fatal(e)
	}
	next, e := p.GetOwnedFarmFingerprint(ctx, integrationOwner, integrationFarm)
	if e != nil || next.Digest != sha256.Sum256(changed) || next.Digest == v.Digest || next.Revision != v.Revision {
		t.Fatal("same revision drift hidden", e)
	}
}
