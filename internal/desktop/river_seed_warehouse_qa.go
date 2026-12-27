package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func (g *riverGame) prepareRiverSeedWarehouseQA(path string, buy bool) (save.RiverRevision, error) {
	legacy := &r.State{
		Version: 1, Player: r.At(54, 92).Center(), Minutes: 360, Remaining: 300, Seed: 123456,
		Coins: 100, Wood: 12, Can: 20, Fields: map[int]r.Plot{},
		Objects: []r.Object{{Kind: r.House, Foot: r.At(49, 92)},
			{Kind: r.Shed, Foot: r.At(51, 100)}, {Kind: r.Well, Foot: r.At(51, 85)}},
	}
	for row := 59; row < 62; row++ {
		for col := 94; col < 98; col++ {
			legacy.Fields[r.At(row, col).ID()] = r.Plot{Moist: 80}
		}
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		return save.RiverRevision{}, err
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		return save.RiverRevision{}, err
	}
	s, revision, err := save.OpenRiverObserved(path)
	if err != nil || !s.LegacyEconomyLoaded {
		return revision, fmt.Errorf("river-debug: seed warehouse legacy fixture did not migrate: %v", err)
	}
	g.s, g.route = s, s.VisitorRoute()
	seed := r.SeedItem(r.CropWheat)
	for row := 59; row < 62; row++ {
		for col := 94; col < 98; col++ {
			if s.Use(r.Sow, r.At(row, col), r.At(0, 1), 0) != 1 {
				return revision, fmt.Errorf("river-debug: could not use the first 12 old starters")
			}
		}
	}
	const initialWood = 12
	stall := r.At(57, 90)
	s.Acquire(r.Stall, false)
	if why := s.Place(r.Object{Kind: r.Stall, Foot: stall}, -1, true); why != "" {
		return revision, fmt.Errorf("river-debug: could not place legitimate existing stall: %s", why)
	}
	for s.Coins >= r.Catalog[r.Fence].Cost {
		s.Acquire(r.Fence, false)
	}
	shed := s.Index(r.At(51, 100))
	if _, ok := s.InventoryShedRef(shed); !ok {
		return revision, fmt.Errorf("river-debug: could not identify historical warehouse")
	}
	if err := qaApproachRiverDoor(g, shed); err != nil {
		return revision, err
	}
	if err := qaOpenLegacyWoodFromWarehouse(g, shed); err != nil {
		return revision, err
	}
	g.invAction(invMax)
	g.invAction(invConfirm)
	g.invAction(invConfirm)
	if s.Coins != 0 || s.BagQty(seed) != 0 || s.Wood != 0 || s.Objects[shed].Stored != initialWood {
		return revision, fmt.Errorf("river-debug: fixture was not out of cash/seeds with all material held at the warehouse")
	}
	g.closeRiverInventory("")
	// This is the farm seed guide, not the shed: the hint is not authority
	// to transfer from across the farm.
	s.Player = r.StarterPosition().Center()
	g.follow.reset(s.Player)
	g.openFarmPanel(farmShop, -1)
	if !strings.Contains(riverSeedRecoveryHint(s), "Kho: lấy 1 vật liệu") || s.Objects[shed].Stored != initialWood || s.Wood != 0 {
		return revision, fmt.Errorf("river-debug: actual warehouse path is absent or the hint altered state")
	}
	if !buy {
		return revision, nil
	}
	g.farmActivate(fClose)
	if err := qaApproachRiverDoor(g, shed); err != nil {
		return revision, err
	}
	if err := qaOpenLegacyWoodFromWarehouse(g, shed); err != nil {
		return revision, err
	}
	g.invAction(invShedTab)
	g.invAction(invOne)
	g.invAction(invConfirm)
	if !g.inv.review || s.Wood != 0 || s.Objects[shed].Stored != initialWood {
		return revision, fmt.Errorf("river-debug: warehouse preview moved material without confirmation")
	}
	g.invAction(invConfirm)
	if s.Wood != 1 || s.Objects[shed].Stored != initialWood-1 {
		return revision, fmt.Errorf("river-debug: did not withdraw exactly one material")
	}
	g.closeRiverInventory("")
	stallIndex := s.Index(stall)
	if err := qaApproachRiverDoor(g, stallIndex); err != nil {
		return revision, err
	}
	if !g.farmPanel.open || g.farmPanel.mode != farmShipping || g.farmPanel.object != stallIndex {
		return revision, fmt.Errorf("river-debug: exact stall did not open its sales")
	}
	g.farmActivate(fAct + 4)
	if !g.farmPanel.stall.open || s.Wood != 1 || s.Coins != 0 {
		return revision, fmt.Errorf("river-debug: material sale review altered inventory")
	}
	g.activateStallReview(stallConfirm)
	if s.Coins != r.StallMaterialPrice || s.Wood != 0 {
		return revision, fmt.Errorf("river-debug: existing stall did not sell exactly one material")
	}
	g.farmActivate(fClose)
	if err := g.qaTownSeedTrip(r.CropWheat, 1); err != nil {
		return revision, err
	}
	if s.Coins != 0 || s.BagQty(seed) != 1 || s.Objects[shed].Stored != initialWood-1 ||
		s.ShipmentValue() != 0 || s.Economy.LastPayment != 0 || s.Economy.LatestReceipt != nil {
		return revision, fmt.Errorf("river-debug: did not recover wheat via the exact existing no-grant route")
	}
	return revision, nil
}

// E opens the shared warehouse first. Exercise the exact visible Gỗ button,
// then keep the existing guarded local wood-ledger transaction path.
func qaOpenLegacyWoodFromWarehouse(g *riverGame, shed int) error {
	if !g.warehousePanel.open || !g.warehousePanelValid() || g.warehousePanel.index != shed || g.inv.open {
		return fmt.Errorf("river-debug: genuine warehouse interaction did not open the addressed shared storage")
	}
	for _, b := range g.warehouseButtons() {
		if b.id != whWood || !b.enabled {
			continue
		}
		hit := g.warehouseHit(b.b.x+b.b.w/2, b.b.y+b.b.h/2)
		if hit != whWood {
			return fmt.Errorf("river-debug: Gỗ button not hit at visible center")
		}
		g.activateWarehouse(hit)
		if g.warehousePanel.open || !g.inv.open || !g.inv.warehouse {
			return fmt.Errorf("river-debug: genuine warehouse Gỗ button did not open legacy storage")
		}
		ref, ok := g.s.InventoryShedRef(shed)
		if !ok || g.inv.ref != ref {
			return fmt.Errorf("river-debug: legacy storage addressed another shed")
		}
		return nil
	}
	return fmt.Errorf("river-debug: Gỗ button unavailable")
}
