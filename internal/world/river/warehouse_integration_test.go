package river

import (
	"bytes"
	"testing"
)

func TestWarehouseIntegratedAcquirePlacementReturn(t *testing.T) {
	s := New()
	s.Coins, s.Wood = 0, 35
	before := warehouseBytes(t, s)
	s.Acquire(Shed, false)
	s.Acquire(Shed, true)
	if !bytes.Equal(before, warehouseBytes(t, s)) {
		t.Fatal("failed acquire changed save")
	}
	s.Wood++
	s.Acquire(Shed, true)
	if s.Wood != 0 || s.Stock[Shed] != 1 || s.Warehouse == nil || s.Version != 7 || s.WarehouseCapacity() != 36 {
		t.Fatal("craft gate")
	}
	o := Object{Kind: Shed, Foot: At(57, 85)}
	before = warehouseBytes(t, s)
	if reason := s.Place(o, -1, false); reason != "" {
		t.Fatal(reason)
	}
	if !bytes.Equal(before, warehouseBytes(t, s)) {
		t.Fatal("preview changed warehouse")
	}
	copied := o
	copied.WarehouseID = 9
	if s.Place(copied, -1, true) == "" || !bytes.Equal(before, warehouseBytes(t, s)) {
		t.Fatal("copied identity accepted")
	}
	if reason := s.Place(o, -1, true); reason != "" {
		t.Fatal(reason)
	}
	i := s.Index(o.Foot)
	id := s.Objects[i].WarehouseID
	if id == 0 || s.WarehouseCapacity() != 72 || s.Stock[Shed] != 0 {
		t.Fatal("placement ID/capacity")
	}
	if _, st := s.PreviewBuildingReturn(s.Objects[1].Foot); st != BuildingReturnProtected {
		t.Fatal("starter reclaim allowed")
	}
	s.Objects[i].Stored = 1
	if _, st := s.PreviewBuildingReturn(o.Foot); st != BuildingReturnHasPayload {
		t.Fatal("wood reclaim allowed")
	}
	s.Objects[i].Stored = 0
	q, st := s.PreviewBuildingReturn(o.Foot)
	if st != BuildingReturnReady {
		t.Fatal(st)
	}
	s.Warehouse.Goods = map[FarmItem]int{MilkItem: 37 * StackLimit}
	if s.CommitBuildingReturn(q) != BuildingReturnHasPayload {
		t.Fatal("stale capacity reclaim allowed")
	}
	s.Warehouse.Goods = nil
	q, st = s.PreviewBuildingReturn(o.Foot)
	if st != BuildingReturnReady || s.CommitBuildingReturn(q) != BuildingReturnDone {
		t.Fatal("empty reclaim denied", st)
	}
	if s.WarehouseCapacity() != 36 || s.Stock[Shed] != 1 || s.Warehouse.NextWarehouseID != id || s.Version != 7 {
		t.Fatal("reclaim identity or marker lost")
	}
	if why := s.Place(o, -1, true); why != "" {
		t.Fatal(why)
	}
	if s.Objects[s.Index(o.Foot)].WarehouseID <= id {
		t.Fatal("reused retired ID")
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	s.Version = 6
	if s.Validate() == nil {
		t.Fatal("V6 marker accepted")
	}
	s.Warehouse = nil
	if s.Validate() == nil {
		t.Fatal("legacy extra shed accepted")
	}
}
