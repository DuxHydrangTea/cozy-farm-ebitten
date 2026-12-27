//go:build !js

package desktop

import (
	"bytes"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func (f *mmoProductionFixture) serviceTarget(k r.Kind) mmoProductiveTarget {
	f.t.Helper()
	f.s.Coins = 100000
	for i, o := range f.s.Objects {
		if o.Kind == k {
			f.s.Player = o.Door().Center()
			if t, ok := mmoProductiveRef(f.s, i); ok {
				if _, _, ok = mmoProductiveResolve(f.view(), t); ok {
					return t
				}
			}
		}
	}
	f.run(protocol.CommandBuildAcquire, protocol.BuildAcquirePayload{Kind: uint8(k), Craft: false})
	found := false
	var place mmoBuildReview
	for dr := -4; dr <= 4 && !found; dr++ {
		for dc := -4; dc <= 4; dc++ {
			cell := r.Locate(f.s.Player).Add(dr, dc)
			var reason string
			place, reason = mmoBuildPlacementReview(f.view(), k, false, protocol.BuildingDestination{Row: cell.Row, Col: cell.Col}, nil)
			if reason == "" {
				found = true
				break
			}
		}
	}
	if !found {
		// Large mill needs a wider legal area than the starter avatar's
		// immediate neighbourhood. Synthetic fixture stance only, not a
		// gameplay teleport; actual build still goes through server intent.
		for row := 53; row <= 76 && !found; row++ {
			for col := 72; col <= 121; col++ {
				o := r.Object{Kind: k, Foot: r.At(row, col)}
				if !f.s.Fits(o.Door().Center()) {
					continue
				}
				f.s.Player = o.Door().Center()
				var reason string
				place, reason = mmoBuildPlacementReview(f.view(), k, false, protocol.BuildingDestination{Row: row, Col: col}, nil)
				if reason == "" {
					found = true
					break
				}
			}
		}
	}
	if !found {
		f.t.Fatalf("no legal %s fixture", r.Catalog[k].Name)
	}
	f.run(place.action, place.payload)
	i := f.s.Index(place.object.Foot)
	f.s.Player = f.s.Objects[i].Door().Center()
	t, ok := mmoProductiveRef(f.s, i)
	if !ok {
		f.t.Fatal("target missing")
	}
	if _, _, ok = mmoProductiveResolve(f.view(), t); !ok {
		f.t.Fatal("actual service door not reachable")
	}
	return t
}
func (f *mmoProductionFixture) serviceQuote(target mmoProductiveTarget, action protocol.CommandType, q mmoFarmServiceSelection) mmoProductiveReview {
	f.t.Helper()
	before := f.raw()
	p, reason := mmoFarmServiceQuote(f.view(), target, action, q)
	if reason != "" || !bytes.Equal(before, f.raw()) {
		f.t.Fatalf("service preview %s: %s", action, reason)
	}
	return p
}
func TestMMOFarmServiceActualWarehouseSilo(t *testing.T) {
	t.Run("warehouse", func(t *testing.T) {
		f := newMMOProductionFixture(t)
		target := f.serviceTarget(r.Shed)
		item := r.ProduceItem(r.CropWheat)
		f.s.Economy.Bag[item] = 200
		m, ok := mmoProductiveRead(f.view(), target)
		if !ok {
			t.Fatal("model")
		}
		q := mmoFarmServiceSelection{choice: mmoServiceChoice{item: item}, selected: true, quantity: 150}
		if mmoServiceMax(f.s, target, q, m.service) != 200 {
			t.Fatal("exact max")
		}
		p := f.serviceQuote(target, protocol.CommandWarehouseDeposit, q)
		res := f.run(p.action, p.payload)
		if res.Inventory.WarehouseID == 0 || f.s.WarehouseQty(item) != 150 {
			t.Fatal("warehouse transfer")
		}
		if _, reason := mmoFarmServiceQuote(f.view(), target, protocol.CommandWarehouseWithdraw, q); reason == "" {
			t.Fatal("zero id wildcard")
		}
		target.id = res.Inventory.WarehouseID
		q.quantity = 70
		q.withdraw = true
		p = f.serviceQuote(target, protocol.CommandWarehouseWithdraw, q)
		f.run(p.action, p.payload)
		if f.s.WarehouseQty(item) != 80 || f.s.BagQty(item) != 120 {
			t.Fatal("withdraw delta")
		}
		f.s.Player = r.FarmTownGate().Center()
		if _, reason := mmoFarmServiceQuote(f.view(), target, protocol.CommandWarehouseWithdraw, q); reason == "" {
			t.Fatal("remote warehouse")
		}
	})
	t.Run("silo", func(t *testing.T) {
		f := newMMOProductionFixture(t)
		target := f.serviceTarget(r.Silo)
		f.s.Economy.Bag[r.RationItem] = 12
		q := mmoFarmServiceSelection{quantity: 5}
		p := f.serviceQuote(target, protocol.CommandSiloDeposit, q)
		f.run(p.action, p.payload)
		q.quantity = 3
		q.withdraw = true
		p = f.serviceQuote(target, protocol.CommandSiloWithdraw, q)
		f.run(p.action, p.payload)
		old := f.s.Silo.Auto
		p = f.serviceQuote(target, protocol.CommandSiloToggleAuto, q)
		f.run(p.action, p.payload)
		if f.s.Silo.Rations != 2 || f.s.BagQty(r.RationItem) != 10 || f.s.Silo.Auto == old {
			t.Fatal("silo transfer/toggle")
		}
	})
}
func TestMMOFarmServiceActualGreenhouseAndStations(t *testing.T) {
	t.Run("glass", func(t *testing.T) {
		f := newMMOProductionFixture(t)
		target := f.serviceTarget(r.Glass)
		item := r.ProduceItem(r.CropWheat)
		f.s.Economy.Bag = map[r.FarmItem]int{item: 100}
		q := mmoFarmServiceSelection{selected: true, choice: mmoServiceChoice{crop: r.CropWheat, item: item}, quantity: 1}
		p := f.serviceQuote(target, protocol.CommandGreenhouseSeed, q)
		f.run(p.action, p.payload)
		if f.s.BagQty(item) != 0 || f.s.BagQty(r.SeedItem(r.CropWheat)) != 2 {
			t.Fatal("seed conversion")
		}
		f.s.Wood = 10
		p = f.serviceQuote(target, protocol.CommandLegacyBatchStart, q)
		f.run(p.action, p.payload)
		f.syncTo(f.s.Objects[f.s.Index(target.foot)].RealtimeWorkDueMinute)
		p = f.serviceQuote(target, protocol.CommandLegacyBatchSell, q)
		res := f.run(p.action, p.payload)
		if res.Quantity != 3 || f.s.Objects[f.s.Index(target.foot)].Stored != 0 {
			t.Fatal("legacy payout")
		}
	})
	for _, k := range []r.Kind{r.Mill, r.Windmill} {
		t.Run(r.Catalog[k].Name, func(t *testing.T) {
			f := newMMOProductionFixture(t)
			target := f.serviceTarget(k)
			item := r.ProduceItem(r.CropPurpleBerry)
			f.s.Economy.Bag = map[r.FarmItem]int{item: 320}
			q := mmoFarmServiceSelection{selected: true, choice: mmoServiceChoice{crop: r.CropPurpleBerry, item: item, recipe: 0}, quantity: 2}
			p := f.serviceQuote(target, protocol.CommandStationStart, q)
			res := f.run(p.action, p.payload)
			if res.Service.Ref.StationID == "" || res.Service.Job.ID == 0 || f.s.BagQty(item) != 0 || f.s.BagQty(r.BerryJamItem) != 0 {
				t.Fatal("station start escrow")
			}
			if _, reason := mmoFarmServiceQuote(f.view(), target, protocol.CommandStationStart, q); reason == "" {
				t.Fatal("empty station id wildcard")
			}
			target.stationID = res.Service.Ref.StationID
			q.jobID = res.Service.Job.ID
			if _, reason := mmoFarmServiceQuote(f.view(), target, protocol.CommandStationCollect, q); reason == "" {
				t.Fatal("premature collect")
			}
			f.syncTo(res.Service.Job.ReadyMinute)
			p = f.serviceQuote(target, protocol.CommandStationCollect, q)
			f.run(p.action, p.payload)
			if f.s.BagQty(r.BerryJamItem) != 2 {
				t.Fatal("actual station output")
			}
		})
	}
	t.Run("stall", func(t *testing.T) {
		f := newMMOProductionFixture(t)
		target := f.serviceTarget(r.Stall)
		f.s.Wood = 20
		before := f.s.Coins
		p := f.serviceQuote(target, protocol.CommandStallMaterialSell, mmoFarmServiceSelection{quantity: 5})
		f.run(p.action, p.payload)
		if f.s.Coins-before != 1000 || f.s.Wood != 15 {
			t.Fatal("actual wood sale")
		}
	})
}
