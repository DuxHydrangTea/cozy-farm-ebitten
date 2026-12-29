package server

import (
	"bytes"
	"encoding/json"
	"testing"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// XP is non-secret authoritative state, unlike the private fishing seed.
// The HTTP projection must preserve it byte-exactly and remain readable by
// the client's existing V1 raw snapshot JSON envelope (no wire bump).
func TestXP01FarmProjectionPreservesTotal(t *testing.T) {
	_, auth, farm := fixture()
	f := projectionFixture(t, true)
	s, err := domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	s.TotalXP = 246
	f.Data, err = json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	original := bytes.Clone(f.Data)
	h := NewHandler(auth, &projectionBackend{fakeFarm: farm, snapshot: f})
	w := call(h, "GET", protocol.RouteFarm, "", testToken)
	var body protocol.FarmResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || !protocol.ValidResponseObject(body.Snapshot, protocol.MaxSnapshotBytes) {
		t.Fatal("XP snapshot not readable", w.Code)
	}
	expected := bytes.Replace(original, []byte(`"seed":18446744073709550001`), []byte(`"seed":1`), 1)
	if !bytes.Equal(body.Snapshot, expected) || !bytes.Equal(f.Data, original) {
		t.Fatal("projection changed authoritative fields or storage bytes")
	}
	var clientState r.State
	if err := json.Unmarshal(body.Snapshot, &clientState); err != nil || clientState.ValidateLoaded() != nil || clientState.TotalXP != 246 || clientState.Level != s.Level || clientState.Fishing.Seed != 1 {
		t.Fatal("client view lost XP or exposed private seed", err)
	}
}
