package save

import (
	"bytes"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFarmMigrationAndSettlementRoundtrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "river-v1.json")
	s := r.New()
	s.Economy = nil
	s.Minutes = r.Day + 359
	s.Coins = 79
	var pen int
	for i, o := range s.Objects {
		if o.Kind == r.Coop {
			pen = i
			break
		}
	}
	s.Objects[pen].Herd[0].Goods = 17
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p, raw, 0600); err != nil {
		t.Fatal(err)
	}
	migrated, err := OpenRiver(p)
	if err != nil || migrated.Objects[pen].LegacyGoods != 17 || migrated.Coins != 79 {
		t.Fatal("migration", err)
	}
	if !migrated.CollectPen(pen) || migrated.BagQty(r.LegacyItem) != 17 || !migrated.Ship(r.LegacyItem, 17) {
		t.Fatal("legacy entitlements")
	}
	if err = SaveRiver(p, migrated); err != nil {
		t.Fatal(err)
	}
	bak, err := os.ReadFile(p + ".pre-farm-economy.bak")
	if err != nil || !bytes.Equal(bak, raw) {
		t.Fatal("backup", err)
	}
	again, err := OpenRiver(p)
	if err != nil || again.ShipmentValue() != 85 || again.BagQty(r.LegacyItem) != 0 {
		t.Fatal("before dawn", err)
	}
	again.Advance(1)
	if again.Coins != 164 || again.ShipmentValue() != 0 {
		t.Fatal("payment")
	}
	again.DebugGrowth = 120
	if err = SaveRiver(p, again); err != nil {
		t.Fatal(err)
	}
	next, err := OpenRiver(p)
	if err != nil || next.DebugGrowth != 0 || next.Coins != 164 {
		t.Fatal("reload", err)
	}
	next.Advance(r.Day)
	if next.Coins != 164 {
		t.Fatal("duplicate")
	}
}
