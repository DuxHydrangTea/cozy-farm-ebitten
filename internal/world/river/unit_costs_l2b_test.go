package river

import (
	"errors"
	"math"
	"testing"
)

// Isolate state-aware quote/transaction layer against a legitimate V11
// starter. L1's detached migration owns other ledgers; no private save.
func unitCostV12(t *testing.T) *State {
	t.Helper()
	s := lifecycleFarm(t)
	s.UnitEconomy = true
	s.Version = UnitEconomySaveVersion
	s.Coins = 100000
	s.Wood = 100
	s.Economy.Bag = map[FarmItem]int{StoneItem: 50, OreItem: 8}
	return s
}
func TestUnitCostBuildAndPenQuote(t *testing.T) {
	s := unitCostV12(t)
	old := New()
	for _, kind := range []Kind{Shed, Fence, Gate, Barn, Coop, Lamp, Silo} {
		if s.BuildCost(kind, false) != 100*old.BuildCost(kind, false) || s.BuildCost(kind, true) != old.BuildCost(kind, true) {
			t.Fatal(kind, "material or coin cost scaled incorrectly")
		}
	}
	for _, kind := range []Kind{Coop, Barn} {
		for tier := 2; tier <= 3; tier++ {
			base, ok := PenUpgradePrice(kind, tier)
			newPrice, ok2 := s.PenUpgradePrice(kind, tier)
			if !ok || !ok2 || newPrice.Coins != 100*base.Coins || newPrice.Wood != base.Wood || newPrice.Stone != base.Stone {
				t.Fatal(kind, tier, base, newPrice)
			}
		}
		i := penIndex(t, s, kind)
		ref, ok := s.PenRefAt(i)
		if !ok {
			t.Fatal("pen reference")
		}
		q := s.QuotePenAction(ref, PenBuyAnimal)
		if !q.Enabled || q.Cost.Coins != 100*PenAnimalPrice(kind) {
			t.Fatal(q)
		}
		before := s.Coins
		count := len(s.Objects[i].Herd)
		if !s.BuyAnimal(i) || s.Coins != before-q.Cost.Coins || len(s.Objects[i].Herd) != count+1 || s.Objects[i].Herd[count].LifeStage != AnimalJuvenile {
			t.Fatal("purchase")
		}
	}
}
func TestUnitCostToolTreeWarehouseAndInterior(t *testing.T) {
	s := unitCostV12(t)
	c := DefaultToolUpgradeCatalog()
	p := ToolProgress{}
	ticket, err := s.PreviewToolUpgrade(&p, c, UpgradeAxe, true)
	if err != nil || ticket.Offer().Price != (ToolUpgradePrice{Coins: 12000, Wood: 10, Ore: 4}) {
		t.Fatal(ticket, err)
	}
	cash, wood, ore := s.Coins, s.Wood, s.BagQty(OreItem)
	if _, err = s.CommitToolUpgrade(&p, c, ticket, true); err != nil || s.Coins != cash-12000 || s.Wood != wood-10 || s.BagQty(OreItem) != ore-4 || p.Axe != 1 {
		t.Fatal("forge", err)
	}
	c.Hoe.Coins = math.MaxInt32
	if _, err = s.PreviewToolUpgrade(&p, c, UpgradeHoe, true); !errors.Is(err, ErrUnitEconomyOverflow) {
		t.Fatal("overflow custom quote", err)
	}
	warehouseGoTo(s, 1)
	cash, wood, stone := s.Coins, s.Wood, s.BagQty(StoneItem)
	q := warehouseDo(t, s, 1, WarehouseUpgrade, 0, 0)
	if q.Cost != (WarehouseCost{Coins: 7200, Wood: 12, Stone: 4}) || s.Coins != cash-7200 || s.Wood != wood-12 || s.BagQty(StoneItem) != stone-4 || s.Objects[1].WarehouseLevel != 2 {
		t.Fatal("warehouse upgrade", q)
	}
	forestryVisit(t, s)
	for i, sp := range s.TreeCatalog() {
		base := TreeCatalog()[i]
		if sp.UnitPrice != base.UnitPrice*100 || sp.GrowDays != base.GrowDays || sp.WoodYield != base.WoodYield {
			t.Fatal(sp)
		}
		req := TreeActionRequest{Action: TreeBuy, Species: sp.ID, Quantity: 2}
		b := s.Coins
		stock := s.TreeStock(sp.ID)
		tk, err := s.BeginTreeAction(req)
		if err != nil {
			t.Fatal(req, err)
		}
		q, err := s.CommitTreeAction(tk)
		if err != nil || q.Quote.UnitPrice != sp.UnitPrice || q.Quote.Total != 2*sp.UnitPrice || s.Coins != b-q.Quote.Total || s.TreeStock(sp.ID) != stock+2 {
			t.Fatal(q, err)
		}
	}
	// Independent authored fixture, real interior transaction; other ledgers
	// untouched by this local marker-only price witness.
	in := enterTestInterior(t)
	in.UnitEconomy = true
	in.Version = UnitEconomySaveVersion
	in.Coins = 1200
	ev := commitInterior(t, in, InteriorRequest{Operation: InteriorBuy, Decor: "test.bed"})
	if in.Coins != 0 || in.InteriorStock("test.bed") != 1 || ev.Transaction.CoinDelta != -1200 {
		t.Fatal("furniture", ev)
	}
}
func TestUnitCostLegacyBatchAndPortableSaturation(t *testing.T) {
	s, i := legacyBatchTestStation(t, Mill)
	s.UnitEconomy = true
	s.Version = UnitEconomySaveVersion
	s.Objects[i].Stored = 3
	s.Coins = math.MaxInt32 - 1199
	if p := s.PlanLegacyBatch(i); p.CanSell || p.Value != 1200 || s.SellLegacyBatch(i) != 0 || s.Objects[i].Stored != 3 {
		t.Fatal("saturation", p)
	}
	s.Coins = math.MaxInt32 - 1200
	if got := s.SellLegacyBatch(i); got != 1200 || s.Coins != math.MaxInt32 || s.Objects[i].Stored != 0 {
		t.Fatal("exact bound", got)
	}
	s.Objects[i].Stored = math.MaxInt32
	if p := s.PlanLegacyBatch(i); p.CanSell || p.Value != 0 {
		t.Fatal("overflow sale", p)
	}
}
func TestUnitWarehouseFullStackTransferAndSiloBagRoom(t *testing.T) {
	s := unitCostV12(t)
	warehouseGoTo(s, 1)
	wheat := ProduceItem(CropWheat)
	limit := s.ItemStackLimit(wheat)
	s.Warehouse = &WarehouseState{Goods: map[FarmItem]int{wheat: 36*limit - 3}}
	s.Economy.Bag = map[FarmItem]int{wheat: 100}
	if s.ValidateWarehouse() != nil || s.WarehouseView(1).Used != 36 || s.WarehouseMaxDeposit(1, wheat) != 3 {
		t.Fatal("scaled warehouse capacity", s.WarehouseView(1))
	}
	if q := s.QuoteWarehouseAction(1, WarehouseDeposit, wheat, 4); q.Enabled {
		t.Fatal("overfill allowed", q)
	}
	q := warehouseDo(t, s, 1, WarehouseDeposit, wheat, 3)
	if q.AfterUsed != 36 || s.WarehouseQty(wheat) != 36*limit || s.BagQty(wheat) != 97 || s.ValidateWarehouse() != nil {
		t.Fatal("exact deposit", q)
	}
	q = warehouseDo(t, s, 1, WarehouseWithdraw, wheat, 100)
	if q.AfterUsed != 36 || s.WarehouseQty(wheat) != 36*limit-100 || s.BagQty(wheat) != 197 || s.ValidateWarehouse() != nil {
		t.Fatal("exact withdrawal", q)
	}
	if got := s.warehouseItemRoom(wheat, math.MaxInt32-5, math.MaxInt32); got != 5 {
		t.Fatal("portable headroom", got)
	}
	// Ration size unchanged, but mixed V12 crops consume only their physical
	// scaled stacks rather than saturating all 36 bag slots.
	reserve, j := siloFixture(t, 1)
	reserve.UnitEconomy = true
	reserve.Version = UnitEconomySaveVersion
	reserve.Silo.Rations = 12
	reserve.Economy.Bag = map[FarmItem]int{wheat: 35 * limit, RationItem: StackLimit - 2}
	if v := reserve.SiloView(j); v.WithdrawMax != 2 {
		t.Fatal("scaled crop mistaken for full bag", v)
	}
	siloAction(t, reserve, j, SiloWithdraw, 2)
	if reserve.Silo.Rations != 10 || reserve.BagQty(RationItem) != StackLimit || reserve.BagQty(wheat) != 35*limit {
		t.Fatal("silo transfer")
	}
}
