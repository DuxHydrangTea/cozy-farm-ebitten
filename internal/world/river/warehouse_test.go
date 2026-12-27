package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func warehouseBytes(t *testing.T, s *State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func warehouseGoTo(s *State, i int) { s.Player = s.Objects[i].Door().Center() }
func warehouseDo(t *testing.T, s *State, i int, a WarehouseAction, item FarmItem, n int) WarehouseQuote {
	t.Helper()
	ticket, err := s.BeginWarehouseAction(i, a, item, n)
	if err != nil {
		t.Fatalf("begin %v %+v", err, s.QuoteWarehouseAction(i, a, item, n))
	}
	q, err := s.CommitWarehouseAction(ticket)
	if err != nil {
		t.Fatal(err)
	}
	return q
}
func warehousePlaceFixture(t *testing.T, s *State) int {
	t.Helper()
	s.MarkWarehouseAcquired()
	s.Stock[Shed]++
	id, ok := s.WarehousePlacementID()
	if !ok {
		t.Fatal("no ID")
	}
	for row := 70; row <= 120; row++ {
		for col := 70; col <= 160; col++ {
			o := Object{Kind: Shed, Foot: At(row, col)}
			if s.Place(o, -1, false) != "" {
				continue
			}
			if s.Place(o, -1, true) != "" {
				t.Fatal("failed actual placement")
			}
			i := s.Index(o.Foot)
			if s.Objects[i].WarehouseID == 0 && !s.RecordWarehousePlacement(i, id) {
				t.Fatal("ID failed")
			}
			if s.Objects[i].WarehouseID != id || s.Objects[i].WarehouseLevel != 1 {
				t.Fatal("invalid allocated ID")
			}
			return i
		}
	}
	t.Fatal("no legal storage footprint")
	return -1
}

func TestWarehouseLegacyReadOnlyAndSharedGoods(t *testing.T) {
	s := New()
	warehouseGoTo(s, 1)
	s.Objects[1].Stored = 13
	v := s.WarehouseView(1)
	if v.Capacity != 36 || v.Level != 1 || !v.Starter || !v.Near || v.StoredWood != 13 || s.Warehouse != nil || s.Version != 1 {
		t.Fatalf("legacy view %+v", v)
	}
	before := warehouseBytes(t, s)
	item := SeedItem(CropWheat)
	tk, err := s.BeginWarehouseAction(1, WarehouseDeposit, item, 5)
	if err != nil {
		t.Fatal(err)
	}
	tk.Cancel()
	if _, err = s.CommitWarehouseAction(tk); !errors.Is(err, ErrWarehouseStale) || !bytes.Equal(before, warehouseBytes(t, s)) {
		t.Fatal("cancel migrated legacy")
	}
	q := warehouseDo(t, s, 1, WarehouseDeposit, item, 5)
	if q.StoredAfter != 5 || s.WarehouseQty(item) != 5 || s.BagQty(item) != 7 || s.Warehouse.NextWarehouseID != 1 || s.Objects[1].WarehouseID != 1 || s.Objects[1].Stored != 13 {
		t.Fatal("deposit did not preserve legacy")
	}
	list := s.WarehouseContents()
	list[0].Quantity = 999
	if s.WarehouseQty(item) != 5 {
		t.Fatal("aliased list")
	}
	i := warehousePlaceFixture(t, s)
	warehouseGoTo(s, i)
	if s.WarehouseView(i).Capacity != 72 || s.WarehouseView(i).StoredWood != 0 || s.Objects[1].Stored != 13 {
		t.Fatal("capacity/storage")
	}
	warehouseDo(t, s, i, WarehouseWithdraw, item, 5)
	if s.WarehouseQty(item) != 0 || s.BagQty(item) != 12 || s.Objects[1].Stored != 13 || s.Warehouse == nil {
		t.Fatal("shared withdrawal")
	}
	if s.ValidateWarehouse() != nil {
		t.Fatal(s.ValidateWarehouse())
	}
}

func TestWarehouseStackRulesAndExactMax(t *testing.T) {
	s := New()
	warehouseGoTo(s, 1)
	s.Warehouse = &WarehouseState{Goods: map[FarmItem]int{ProduceItem(CropWheat): 35*StackLimit + 96}}
	wheat := ProduceItem(CropWheat)
	s.Economy.Bag[wheat] = 6
	before := warehouseBytes(t, s)
	if s.WarehouseView(1).Free != 0 || s.WarehouseMaxDeposit(1, wheat) != 3 || s.WarehouseMaxDeposit(1, SeedItem(CropWheat)) != 0 {
		t.Fatal("matching stack room")
	}
	if q := s.QuoteWarehouseAction(1, WarehouseDeposit, wheat, 5); q.Enabled || q.Reason != WarehouseFull {
		t.Fatal(q)
	}
	if _, err := s.BeginWarehouseAction(1, WarehouseDeposit, wheat, 5); err == nil || !bytes.Equal(before, warehouseBytes(t, s)) {
		t.Fatal("partial or mutated")
	}
	warehouseDo(t, s, 1, WarehouseDeposit, wheat, 3)
	if s.WarehouseQty(wheat) != 36*StackLimit || s.BagQty(wheat) != 3 {
		t.Fatal("exact top up")
	}
	s.Economy.Bag = map[FarmItem]int{SeedItem(CropWheat): 35 * StackLimit, wheat: 97}
	if s.WarehouseMaxWithdraw(1, wheat) != 2 {
		t.Fatal("full bag matching stack")
	}
	warehouseDo(t, s, 1, WarehouseWithdraw, wheat, 2)
	if s.BagQty(wheat) != 99 || s.WarehouseQty(wheat) != 36*StackLimit-2 {
		t.Fatal("exact withdraw")
	}
	if s.WarehouseMaxWithdraw(1, wheat) != 0 {
		t.Fatal("full bag further withdrawal")
	}
}

func TestWarehouseUpgradeCapacityAndReclaimGuard(t *testing.T) {
	s := New()
	warehouseGoTo(s, 1)
	s.Coins = 500
	s.Wood = 1
	s.Economy.Bag[StoneItem] = 0
	before := warehouseBytes(t, s)
	if q := s.QuoteWarehouseAction(1, WarehouseUpgrade, -1, 0); q.Enabled || q.Reason != WarehouseMaterials {
		t.Fatal(q)
	}
	if _, err := s.BeginWarehouseAction(1, WarehouseUpgrade, -1, 0); err == nil || !bytes.Equal(before, warehouseBytes(t, s)) {
		t.Fatal("failed quote changed")
	}
	i := warehousePlaceFixture(t, s)
	warehouseGoTo(s, 1)
	s.Wood = 100
	s.Economy.Bag[StoneItem] = 20
	q := warehouseDo(t, s, 1, WarehouseUpgrade, -1, 0)
	if q.AfterCap != 90 || s.WarehouseView(1).Capacity != 90 || s.WarehouseView(1).Level != 2 || s.Coins != 500-q.Cost.Coins || s.Wood != 100-q.Cost.Wood || s.BagQty(StoneItem) != 20-q.Cost.Stone {
		t.Fatalf("wrong tier/cost %+v", q)
	}
	s.Warehouse.Goods = map[FarmItem]int{MilkItem: 61 * StackLimit}
	if v := s.WarehouseReturnPreview(i); v.Reason != WarehouseReturnCapacity || v.AfterCapacity != 54 || v.MustFree != 7 {
		t.Fatalf("missing 61->54 preview: %+v", v)
	}
	if s.CanReturnWarehouse(1) || s.CanReturnWarehouse(i) {
		t.Fatal("starter or 61->54 return allowed")
	}
	s.Warehouse.Goods[MilkItem] = 54 * StackLimit
	if !s.CanReturnWarehouse(i) {
		t.Fatal("exact remaining capacity")
	}
	s.Objects[i].Stored = 1
	if s.CanReturnWarehouse(i) {
		t.Fatal("local wood orphan")
	}
	s.Objects[i].Stored = 0
	q = warehouseDo(t, s, 1, WarehouseUpgrade, -1, 0)
	if q.NewLevel != 3 || s.WarehouseCapacity() != 108 {
		t.Fatal("tier3")
	}
	if q = s.QuoteWarehouseAction(1, WarehouseUpgrade, -1, 0); q.Enabled || q.Reason != WarehouseMaxTier {
		t.Fatal(q)
	}
	warehouseGoTo(s, i)
	warehouseDo(t, s, i, WarehouseUpgrade, -1, 0)
	if s.CanReturnWarehouse(i) {
		t.Fatal("paid tier must not become generic stock")
	}
}

func TestWarehouseStaleAndMovePreserve(t *testing.T) {
	s := New()
	warehouseGoTo(s, 1)
	item := SeedItem(CropWheat)
	warehouseDo(t, s, 1, WarehouseDeposit, item, 4)
	i := warehousePlaceFixture(t, s)
	warehouseGoTo(s, i)
	tk, err := s.BeginWarehouseAction(i, WarehouseWithdraw, item, 2)
	if err != nil {
		t.Fatal(err)
	}
	old := s.Objects[i]
	moved := false
	for row := 80; row <= 120 && !moved; row++ {
		for col := 70; col <= 160; col++ {
			o := Object{Kind: Shed, Foot: At(row, col)}
			if o.Foot == old.Foot || s.Place(o, i, false) != "" {
				continue
			}
			if s.Place(o, i, true) != "" {
				t.Fatal("move failed")
			}
			moved = true
			break
		}
	}
	if !moved || s.Objects[i].WarehouseID != old.WarehouseID || s.Objects[i].WarehouseLevel != old.WarehouseLevel || s.WarehouseQty(item) != 4 {
		t.Fatal("move lost metadata/stock")
	}
	warehouseGoTo(s, i)
	before := warehouseBytes(t, s)
	if _, err = s.CommitWarehouseAction(tk); !errors.Is(err, ErrWarehouseStale) || !bytes.Equal(before, warehouseBytes(t, s)) {
		t.Fatal("stale move accepted")
	}
	tk, err = s.BeginWarehouseAction(i, WarehouseWithdraw, item, 2)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded State
	if err = json.Unmarshal(warehouseBytes(t, s), &reloaded); err != nil {
		t.Fatal(err)
	}
	rb := warehouseBytes(t, &reloaded)
	if _, err = reloaded.CommitWarehouseAction(tk); !errors.Is(err, ErrWarehouseStale) || !bytes.Equal(rb, warehouseBytes(t, &reloaded)) {
		t.Fatal("cross-reload ticket accepted")
	}
	tk, err = s.BeginWarehouseAction(i, WarehouseWithdraw, item, 2)
	if err != nil {
		t.Fatal(err)
	}
	s.Warehouse.Goods[StoneItem] = 1
	before = warehouseBytes(t, s)
	if _, err = s.CommitWarehouseAction(tk); !errors.Is(err, ErrWarehouseStale) || !bytes.Equal(before, warehouseBytes(t, s)) {
		t.Fatal("changed shared map accepted")
	}
	q := warehouseDo(t, s, i, WarehouseWithdraw, item, 2)
	if q.StoredAfter != 2 || s.WarehouseQty(item) != 2 {
		t.Fatal("fresh transfer")
	}
}

func TestWarehouseValidationRejectsInvalidDurable(t *testing.T) {
	for _, name := range []string{"stock", "id-on-other", "duplicate", "tier", "amount", "marker", "counter", "zero", "baditem"} {
		t.Run(name, func(t *testing.T) {
			s := New()
			i := warehousePlaceFixture(t, s)
			switch name {
			case "stock":
				s.Warehouse = nil
				s.Stock[Shed] = 1
			case "id-on-other":
				s.Objects[0].WarehouseID = 1
			case "duplicate":
				s.Objects[1].WarehouseID = s.Objects[i].WarehouseID
				s.Objects[1].WarehouseLevel = 1
			case "tier":
				s.Objects[i].WarehouseLevel = 4
			case "amount":
				s.Warehouse.Goods = map[FarmItem]int{MilkItem: 73 * StackLimit}
			case "marker":
				s.Warehouse = nil
			case "counter":
				s.Warehouse.NextWarehouseID = 0
			case "zero":
				s.Warehouse.Goods = map[FarmItem]int{MilkItem: 0}
			case "baditem":
				s.Warehouse.Goods = map[FarmItem]int{FarmItem(-1): 1}
			}
			if s.ValidateWarehouse() == nil {
				t.Fatal("invalid state accepted")
			}
		})
	}
}
