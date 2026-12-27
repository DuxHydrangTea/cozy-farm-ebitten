package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func quantityInput(item r.FarmItem, n int) string {
	return fmt.Sprintf(`{"item_id":%d,"quantity":%d}`, item, n)
}
func warehouseInput(o r.Object, item r.FarmItem, n int) string {
	return fmt.Sprintf(`{"warehouse_id":%d,"row":%d,"col":%d,"item_id":%d,"quantity":%d}`, o.WarehouseID, o.Foot.Row, o.Foot.Col, item, n)
}
func stationInput(o r.Object) string {
	return fmt.Sprintf(`{"kind":%d,"row":%d,"col":%d}`, o.Kind, o.Foot.Row, o.Foot.Col)
}
func stallInput(o r.Object, n int) string {
	return fmt.Sprintf(`{"row":%d,"col":%d,"quantity":%d}`, o.Foot.Row, o.Foot.Col, n)
}

func TestM2InventoryShippingV12ExactAndDawnPayment(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	item := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[item] = 250
	coins := s.Coins
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "ship", quantityInput(item, 251), ErrInvalidAction)
	rejectField(t, f, epoch, "ship", quantityInput(r.SeedItem(r.CropWheat), 1), ErrInvalidAction)
	rejectField(t, f, epoch, "ship", `{"item_id":32,"quantity":1,"price":1000}`, ErrInvalidAction)
	shipped, res := action(t, f, epoch, "ship", quantityInput(item, 120))
	a := decoded(t, shipped)
	if res.Quantity != 120 || res.Inventory.ShippingDelta != 120 || res.Inventory.Bag[0].Delta != -120 || a.BagQty(item) != 130 || a.ShipQty(item) != 120 || a.Coins != coins || a.ItemPrice(item) != 6 {
		t.Fatal(res)
	}
	rejectField(t, shipped, epoch, "withdraw_ship", quantityInput(item, 121), ErrInvalidAction)
	next, res := action(t, shipped, epoch, "withdraw_ship", quantityInput(item, 20))
	a = decoded(t, next)
	if res.Inventory.ShippingDelta != -20 || res.Inventory.Bag[0].Delta != 20 || a.BagQty(item) != 150 || a.ShipQty(item) != 100 || a.Coins != coins {
		t.Fatal(res)
	}
	// The same server-owned observation is reconciled in bounded sync steps.
	at := epoch.Add(24 * time.Hour)
	for i := 0; i < 2; i++ {
		step, err := Sync(context.Background(), next, at)
		if err != nil {
			t.Fatal(err)
		}
		next = step.Farm
	}
	a = decoded(t, next)
	receipt := a.Economy.LatestReceipt
	if a.ShipQty(item) != 0 || a.Coins != coins+600 || receipt == nil || receipt.Total != 600 || receipt.Lines[0].Quantity != 100 || receipt.Lines[0].UnitPrice != 6 {
		t.Fatal(a.Coins, receipt, a.ShipQty(item))
	}
	again, err := Sync(context.Background(), next, at)
	if err != nil || again.Changed || !bytes.Equal(again.Farm.Data, next.Data) {
		t.Fatal(err)
	}
}

func TestM2InventoryShippingBagAndZoneDenials(t *testing.T) {
	s := decoded(t, fresh(t))
	item := r.ProduceItem(r.CropWheat)
	s.Economy.Bag = map[r.FarmItem]int{r.RationItem: s.ItemStackLimit(r.RationItem) * r.BagSlots}
	s.Economy.Shipping[item] = 100
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "withdraw_ship", quantityInput(item, 1), ErrBagFull)
	s = decoded(t, fresh(t))
	s.Economy.Bag[item] = 100
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town fixture")
	}
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "ship", quantityInput(item, 1), ErrInvalidAction)
	rejectField(t, f, epoch, "farm_process", `{"recipe_id":1,"batches":1}`, ErrInvalidAction)
	rejectField(t, f, epoch, "cut_fodder", `{}`, ErrInvalidAction)
}

func TestM2InventoryWarehouseIdentityRangeAndExactTransfer(t *testing.T) {
	s := decoded(t, fresh(t))
	item := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[item] = 200
	o := s.Objects[1]
	if o.Kind != r.Shed {
		t.Fatal(o.Kind)
	}
	s.Player = r.FarmTownGate().Center()
	far := fieldSnapshot(t, s)
	if s.WarehouseView(1).Near {
		t.Fatal("far fixture unexpectedly near")
	}
	rejectField(t, far, epoch, "warehouse_deposit", warehouseInput(o, item, 50), ErrInvalidAction)
	s.Player = o.Door().Center()
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "warehouse_deposit", warehouseInput(o, item, 201), ErrInvalidAction)
	forged := o
	forged.WarehouseID = 9999
	rejectField(t, f, epoch, "warehouse_deposit", warehouseInput(forged, item, 1), ErrInvalidAction)
	next, res := action(t, f, epoch, "warehouse_deposit", warehouseInput(o, item, 150))
	a := decoded(t, next)
	current := a.Objects[1]
	if current.WarehouseID == 0 || res.Inventory.WarehouseID != current.WarehouseID || res.Inventory.WarehouseDelta != 150 || res.Inventory.Bag[0].Delta != -150 || a.BagQty(item) != 50 || a.WarehouseQty(item) != 150 || a.Coins != s.Coins {
		t.Fatal(res)
	}
	if o.WarehouseID != current.WarehouseID {
		rejectField(t, next, epoch, "warehouse_withdraw", warehouseInput(o, item, 1), ErrInvalidAction)
	}
	next, res = action(t, next, epoch, "warehouse_withdraw", warehouseInput(current, item, 70))
	a = decoded(t, next)
	if a.BagQty(item) != 120 || a.WarehouseQty(item) != 80 || res.Inventory.WarehouseDelta != -70 || res.Inventory.Bag[0].Delta != 70 {
		t.Fatal(res)
	}
	a.Economy.Bag = map[r.FarmItem]int{r.RationItem: a.ItemStackLimit(r.RationItem) * r.BagSlots}
	full := fieldSnapshot(t, a)
	rejectField(t, full, epoch, "warehouse_withdraw", warehouseInput(current, item, 1), ErrBagFull)
	// Full shared storage still accepts one unit in the partial matching stack.
	a.Economy.Bag = map[r.FarmItem]int{item: 10}
	a.Warehouse.Goods[item] = a.WarehouseCapacity()*a.ItemStackLimit(item) - 1
	pool := fieldSnapshot(t, a)
	rejectField(t, pool, epoch, "warehouse_deposit", warehouseInput(current, item, 2), ErrInvalidAction)
	_, res = action(t, pool, epoch, "warehouse_deposit", warehouseInput(current, item, 1))
	if res.Inventory.WarehouseDelta != 1 {
		t.Fatal(res)
	}
}

func TestM2InventoryF2WorkshopAndDailyFodder(t *testing.T) {
	s := decoded(t, fresh(t))
	w := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[w] = 200
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "farm_process", `{"recipe_id":1,"batches":3}`, ErrInvalidAction)
	rejectField(t, f, epoch, "farm_process", `{"recipe_id":1,"batches":1,"output":100}`, ErrInvalidAction)
	next, res := action(t, f, epoch, "farm_process", `{"recipe_id":1,"batches":2}`)
	a := decoded(t, next)
	if res.Affected != 2 || res.Quantity != 2 || res.Inventory.Bag[0].Delta != -200 || res.Inventory.Bag[1].Delta != 2 || a.BagQty(w) != 0 || a.BagQty(r.FlourItem) != s.BagQty(r.FlourItem)+2 || a.Coins != s.Coins {
		t.Fatal(res)
	}
	next, res = action(t, next, epoch, "cut_fodder", `{}`)
	a = decoded(t, next)
	if res.Quantity != r.DailyFodder || res.Inventory.Bag[0].Delta != r.DailyFodder || a.BagQty(r.RationItem) != s.BagQty(r.RationItem)+r.DailyFodder {
		t.Fatal(res)
	}
	rejectField(t, next, epoch, "cut_fodder", `{}`, ErrInvalidAction)
}

func inventoryPlaceFixture(t *testing.T, s *r.State, k r.Kind) r.Object {
	t.Helper()
	s.Stock[k] = 1
	for row := 53; row <= 76; row++ {
		for col := 72; col <= 121; col++ {
			o := r.Object{Kind: k, Foot: r.At(row, col)}
			if !s.Fits(o.Door().Center()) || s.Place(o, -1, false) != "" {
				continue
			}
			if s.Place(o, -1, true) != "" {
				t.Fatal("preview differed")
			}
			s.Player = o.Door().Center()
			return s.Objects[s.Index(o.Foot)]
		}
	}
	t.Fatalf("no valid station %d", k)
	return r.Object{}
}

func TestM2InventoryPhysicalStallAndLegacyBatch(t *testing.T) {
	s := decoded(t, fresh(t))
	stall := inventoryPlaceFixture(t, s, r.Stall)
	wood, coins := s.Wood, s.Coins
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "stall_material_sell", stallInput(stall, wood+1), ErrInvalidAction)
	next, res := action(t, f, epoch, "stall_material_sell", stallInput(stall, 2))
	a := decoded(t, next)
	if res.Inventory.WoodDelta != -2 || res.Inventory.CoinDelta != 400 || a.Wood != wood-2 || a.Coins != coins+400 {
		t.Fatal(res)
	}
	a.Coins = a.CoinBalanceLimit() - 199
	rejectField(t, fieldSnapshot(t, a), epoch, "stall_material_sell", stallInput(stall, 1), ErrInvalidAction)
	a.Player = r.FarmTownGate().Center()
	a.Coins = coins
	if inventoryDoorNear(a, a.Index(stall.Foot)) {
		t.Fatal("far fixture unexpectedly near")
	}
	rejectField(t, fieldSnapshot(t, a), epoch, "stall_material_sell", stallInput(stall, 1), ErrInvalidAction)

	s = decoded(t, fresh(t))
	station := inventoryPlaceFixture(t, s, r.Mill)
	f = fieldSnapshot(t, s)
	wood, coins = s.Wood, s.Coins
	rejectField(t, f, epoch, "legacy_batch_sell", stationInput(station), ErrInvalidAction)
	running, res := action(t, f, epoch, "legacy_batch_start", stationInput(station))
	a = decoded(t, running)
	idx := a.Index(station.Foot)
	if res.Inventory.WoodDelta != -2 || res.Inventory.DueMinute != a.Minutes+361 || a.Wood != wood-2 || a.Objects[idx].Work != 6 {
		t.Fatal(res)
	}
	rejectField(t, running, epoch.Add(360*time.Minute), "legacy_batch_sell", stationInput(station), ErrInvalidAction)
	rejectField(t, running, epoch, "legacy_batch_start", stationInput(station), ErrInvalidAction)
	at := epoch.Add(361 * time.Minute)
	paid, res := action(t, running, at, "legacy_batch_sell", stationInput(station))
	a = decoded(t, paid)
	idx = a.Index(station.Foot)
	if res.Quantity != 3 || res.Inventory.LegacyGoodsDelta != -3 || res.Inventory.CoinDelta != 1200 || a.Coins != coins+1200 || a.Objects[idx].Stored != 0 || a.Objects[idx].Work != 0 || a.BagQty(r.LegacyItem) != s.BagQty(r.LegacyItem) {
		t.Fatal(res)
	}
	rejectField(t, paid, at, "legacy_batch_sell", stationInput(station), ErrInvalidAction)
}

func TestM2InventoryCapacityFailuresRemainAtomic(t *testing.T) {
	s := decoded(t, fresh(t))
	item := r.ProduceItem(r.CropWheat)
	s.Economy.Bag = map[r.FarmItem]int{item: 10}
	s.Economy.Shipping[item] = s.ItemLedgerLimit(item) - 1
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "ship", quantityInput(item, 2), ErrInvalidAction)
	next, res := action(t, f, epoch, "ship", quantityInput(item, 1))
	if decoded(t, next).ShipQty(item) != s.ItemLedgerLimit(item) || res.Quantity != 1 {
		t.Fatal(res)
	}
	s = decoded(t, fresh(t))
	s.Economy.Bag = map[r.FarmItem]int{item: 200, r.RationItem: s.ItemStackLimit(r.RationItem) * (r.BagSlots - 1)}
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "farm_process", `{"recipe_id":1,"batches":1}`, ErrBagFull)
	rejectField(t, f, epoch, "cut_fodder", `{}`, ErrBagFull)
}

func TestM2InventoryCanonicalFingerprint(t *testing.T) {
	ctx := context.Background()
	p, err := PrepareCommand(ctx, epoch, 0, Command{"ship", json.RawMessage(`{"item_id":32,"quantity":100}`)})
	if err != nil {
		t.Fatal(err)
	}
	eq, err := PrepareCommand(ctx, epoch.Add(time.Hour), 0, Command{"ship", json.RawMessage(`{"quantity":100,"item_id":32}`)})
	if err != nil || p.Hash != eq.Hash {
		t.Fatal(err)
	}
	changed, err := PrepareCommand(ctx, epoch, 0, Command{"ship", json.RawMessage(`{"item_id":32,"quantity":101}`)})
	if err != nil || p.Hash == changed.Hash {
		t.Fatal(err)
	}
}

// commerceSweepFixture builds a true collision witness, not a stubbed reach
// response: both endpoints fit and are 24 px apart; a legal fence is placed
// between them and blocks the swept player sole. The clear snapshot has the
// same server-owned station/position and inventory, before adding the fence.
func commerceSweepFixture(t *testing.T, k r.Kind, ready bool) (Farm, Farm, r.Object) {
	t.Helper()
	s := decoded(t, fresh(t))
	o := inventoryPlaceFixture(t, s, k)
	i := s.Index(o.Foot)
	if ready {
		s.Objects[i].Stored = 3
	}
	d := o.Door()
	s.Stock[r.Fence]++
	for _, v := range []struct {
		offset world.Vec
		rail   r.Cell
	}{
		{world.Vec{X: 24}, d.Add(0, 1)},
		{world.Vec{X: -24}, d.Add(0, -1)},
		{world.Vec{Y: 24}, d.Add(1, 0)},
		{world.Vec{Y: -24}, d.Add(-1, 0)},
	} {
		s.Player = d.Center().Add(v.offset)
		// Confirm real legal reach before introducing the barrier.
		if !s.Fits(s.Player) || !s.Fits(d.Center()) || world.Dist2(s.Player, d.Center()) != 24*24 || !s.CommerceServiceDoorNear(i) {
			continue
		}
		fence := r.Object{Kind: r.Fence, Foot: v.rail}
		if s.Place(fence, -1, false) != "" {
			continue
		}
		clear := fieldSnapshot(t, s)
		if s.Place(fence, -1, true) != "" {
			t.Fatal("legal fence preview differed")
		}
		if s.Fits(s.Player) && s.Fits(d.Center()) && world.Dist2(s.Player, d.Center()) == 24*24 && !s.CommerceServiceDoorNear(i) {
			return clear, fieldSnapshot(t, s), o
		}
		if !s.Remove(s.Index(v.rail)) {
			t.Fatal("fixture could not undo fence")
		}
	}
	t.Fatalf("no real sweep blocker for kind %d", k)
	return Farm{}, Farm{}, r.Object{}
}

func TestM2InventoryPhysicalCommandsRejectThroughFence(t *testing.T) {
	for _, tc := range []struct {
		kind    r.Kind
		command string
		ready   bool
	}{
		{r.Stall, "stall_material_sell", false},
		{r.Mill, "legacy_batch_start", false},
		{r.Windmill, "legacy_batch_sell", true},
		{r.Glass, "legacy_batch_sell", true},
	} {
		t.Run(fmt.Sprintf("%s_%d", tc.command, tc.kind), func(t *testing.T) {
			clear, blocked, o := commerceSweepFixture(t, tc.kind, tc.ready)
			payload := stationInput(o)
			if tc.kind == r.Stall {
				payload = stallInput(o, 1)
			}
			// Successful action at identical legal unobstructed endpoints.
			_, res := action(t, clear, epoch, tc.command, payload)
			if res.Affected != 1 || res.Inventory == nil {
				t.Fatal(res)
			}
			// With the fence, source and target both still fit and 24 px
			// separation is within the legacy distance guard. No transaction.
			b := decoded(t, blocked)
			if !b.Fits(b.Player) || !b.Fits(o.Door().Center()) ||
				world.Dist2(b.Player, o.Door().Center()) != 24*24 || b.CommerceServiceDoorNear(b.Index(o.Foot)) {
				t.Fatal("invalid blocked fixture")
			}
			rejectField(t, blocked, epoch, tc.command, payload, ErrInvalidAction)
		})
	}
}
