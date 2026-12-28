//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// The storage generation is exclusively server-side. The client only
// installs complete, owned, validated V12 views regardless of backend layout.
func TestMMOStorageV2InstallOwnerAndEnvelope(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*client.Loaded)
	}{
		{"foreign-account", func(v *client.Loaded) { v.Profile.Account.ID = "other" }},
		{"foreign-profile-farm", func(v *client.Loaded) { v.Profile.FarmID = "other" }},
		{"foreign-farm", func(v *client.Loaded) { v.Farm.FarmID = "other" }},
		{"foreign-appearance", func(v *client.Loaded) { v.Profile.AppearanceID = "other" }},
		{"wire-v13", func(v *client.Loaded) { v.Farm.SchemaVersion = 13 }},
		{"wire-v11", func(v *client.Loaded) { v.Farm.SchemaVersion = 11 }},
		{"missing-snapshot", func(v *client.Loaded) { v.Farm.Snapshot = nil }},
		{"wrong-cursor", func(v *client.Loaded) { v.Farm.LastSimulatedAt = v.Farm.LastSimulatedAt.Add(time.Second) }},
		{"clock-before-cursor", func(v *client.Loaded) { v.Farm.ServerTime = v.Farm.LastSimulatedAt.Add(-time.Second) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m, original := makeMMOCommandQA(t)
			p := g.preview
			loaded := client.Loaded{Profile: client.Profile{Account: m.a.Account, FarmID: m.a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}, Farm: m.farm}
			s, err := decodeMMOFarm(loaded.Farm)
			if err != nil {
				t.Fatal(err)
			}
			tc.mutate(&loaded)
			if g.installMMOSnapshot(loaded, s) || g.preview != nil || g.loaded.Farm.FarmID != "" || g.lastRevision != 1 {
				t.Fatal("invalid view became active")
			}
			still, _ := json.Marshal(p.s)
			if !bytes.Equal(original, still) || len(g.observedFloor) != 0 || len(m.requests) != 0 {
				t.Fatal("invalid view changed previous projection or floor")
			}
		})
	}
}
func TestMMOStorageV2RevisionFloorAcrossRelogin(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	owner := g.commandOwner()
	owned := client.Loaded{Profile: client.Profile{Account: m.a.Account, FarmID: m.a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}, Farm: m.farm}
	owned.Farm.Revision = 10
	s, err := decodeMMOFarm(owned.Farm)
	if err != nil {
		t.Fatal(err)
	}
	if !g.installMMOSnapshot(owned, s) || g.observedFloor[owner] != 10 {
		t.Fatal("read floor not retained")
	}
	g.resetSession()
	if g.preview != nil || g.cachedPreview != nil || g.lastRevision != 0 || g.observedFloor[owner] != 10 {
		t.Fatal("session isolation or lost per-owner floor")
	}
	g.auth = m.a
	old := owned
	old.Farm.Revision = 9
	if g.installMMOSnapshot(old, s) || g.preview != nil || g.lastRevision != 10 {
		t.Fatal("re-login rolled back an observed revision")
	}
	// The receipt floor may be higher than any installed snapshot.
	if g.acknowledgedFloor == nil {
		g.acknowledgedFloor = make(map[mmoCommandOwner]int64)
	}
	g.acknowledgedFloor[owner] = 12
	if g.installMMOSnapshot(owned, s) || g.lastRevision != 12 {
		t.Fatal("receipt floor lost")
	}
	// Other accounts must not inherit either of the original owner's floors.
	g.resetSession()
	g.auth = m.a
	g.auth.Account.ID = "other-account"
	g.auth.FarmID = "other-farm"
	other := owned
	other.Profile.Account = g.auth.Account
	other.Profile.FarmID = g.auth.FarmID
	other.Farm.FarmID = g.auth.FarmID
	other.Farm.Revision = 1
	g.cachedPreview = &riverGame{s: s} // disposable renderer fixture only
	if !g.installMMOSnapshot(other, s) || g.lastRevision != 1 || g.observedFloor[owner] != 10 || g.observedFloor[g.commandOwner()] != 1 {
		t.Fatal("owner floors mixed")
	}
}
