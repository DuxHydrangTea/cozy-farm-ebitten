package save

import (
	"bytes"
	"path/filepath"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

// Cross-lane witness: an existing busy fleet station can be relocated in a
// V7 farm without changing either reserve, identity, escrow or legacy wood.
func TestExpansionWarehouseSiloAndBusyFleetRoundtrip(t *testing.T) {
	s, oldFoot := processingFleetSaveFixture(t)
	s.Coins = 500
	s.Objects[1].Stored = 7
	place := func(kind r.Kind) int {
		t.Helper()
		if s.Acquire(kind, false) != "Đã thêm vào kho xây dựng" {
			t.Fatal("buy", kind)
		}
		for row := 70; row <= 100; row++ {
			for col := 85; col <= 150; col++ {
				o := r.Object{Kind: kind, Foot: r.At(row, col)}
				if !s.Fits(o.Door().Center()) || s.Place(o, -1, false) != "" || s.Place(o, -1, true) != "" {
					continue
				}
				return s.Index(o.Foot)
			}
		}
		t.Fatal("no legal warehouse/silo", kind)
		return -1
	}
	wh := place(r.Shed)
	si := place(r.Silo)
	whFoot, siFoot := s.Objects[wh].Foot, s.Objects[si].Foot
	whID := s.Objects[wh].WarehouseID
	item := r.SeedItem(r.CropWheat)
	s.Player = s.Objects[wh].Door().Center()
	w, err := s.BeginWarehouseAction(wh, r.WarehouseDeposit, item, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitWarehouseAction(w); err != nil {
		t.Fatal(err)
	}
	s.Player = s.Objects[si].Door().Center()
	ticket, err := s.BeginSiloAction(si, r.SiloDeposit, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitSiloAction(ticket); err != nil {
		t.Fatal(err)
	}
	ticket, err = s.BeginSiloAction(si, r.SiloToggleAuto, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitSiloAction(ticket); err != nil {
		t.Fatal(err)
	}
	station := s.Objects[s.Index(oldFoot)]
	jobs := s.ProcessingJobs(s.Index(oldFoot))
	seq, minute, stock, coins, wood := s.Economy.TransactionSeq, s.Minutes, s.Stock, s.Coins, s.Wood
	bagSeed, bagRation := s.BagQty(item), s.BagQty(r.RationItem)
	nextID := s.NextProcessingStationID
	path := filepath.Join(t.TempDir(), "expanded.json")
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	raw := readProcessingFleetSave(t, path)
	native, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	record := &memoryRiverRecord{primary: bytes.Clone(raw)}
	web, write, err := OpenRiverRecord(record)
	if err != nil {
		t.Fatal(err)
	}
	assertState := func(v *r.State, foot r.Cell) {
		t.Helper()
		widx, sidx, midx := v.Index(whFoot), v.Index(siFoot), v.Index(foot)
		if widx < 3 || sidx < 3 || midx < 3 {
			t.Fatal("missing placed objects")
		}
		o := v.Objects[midx]
		if v.Version != 7 || v.WarehouseCapacity() != 72 || v.WarehouseQty(item) != 3 || v.Objects[widx].WarehouseID != whID || v.Objects[1].Stored != 7 || v.SiloCapacity() != 120 || v.Silo == nil || v.Silo.Rations != 5 || !v.Silo.Auto || v.BagQty(item) != bagSeed || v.BagQty(r.RationItem) != bagRation {
			t.Fatal("shared reserve or legacy wood changed")
		}
		if o.Processing == nil || o.Processing.StationID != station.Processing.StationID || o.Work != station.Work || o.Stored != station.Stored || !reflect.DeepEqual(v.ProcessingJobs(midx), jobs) || v.NextProcessingStationID != nextID || v.Economy.TransactionSeq != seq || v.Minutes != minute || v.Stock != stock || v.Coins != coins || v.Wood != wood {
			t.Fatal("station payload, clock, transaction or escrow changed")
		}
		if _, status := v.PreviewBuildingReturn(foot); status != r.BuildingReturnHasPayload {
			t.Fatal("busy reclaim accepted", status)
		}
	}
	nfoot := moveLoadedFleetStation(t, native, oldFoot)
	wfoot := moveLoadedFleetStation(t, web, oldFoot)
	if nfoot != wfoot {
		t.Fatal("different relocation")
	}
	assertState(native, nfoot)
	assertState(web, wfoot)
	if err = SaveRiverObserved(path, native, &rev); err != nil {
		t.Fatal(err)
	}
	if err = write(web); err != nil {
		t.Fatal(err)
	}
	native, _, err = OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	web, _, err = OpenRiverRecord(record)
	if err != nil {
		t.Fatal(err)
	}
	assertState(native, nfoot)
	assertState(web, wfoot)
}
