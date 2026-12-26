package river

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

func acquirePlaceForReturn(t *testing.T, s *State, kind Kind) Cell {
	t.Helper()
	before := s.Coins
	s.Acquire(kind, false)
	if s.Coins != before-Catalog[kind].Cost {
		t.Fatal("actual catalog buy did not pay once")
	}
	for row := 54; row < 76; row++ {
		for col := 77; col < 117; col++ {
			p := At(row, col)
			o := Object{Kind: kind, Foot: p}
			if s.Place(o, -1, false) != "" {
				continue
			}
			if why := s.Place(o, -1, true); why != "" {
				t.Fatal("legal preview disagreed with place", p, why)
			}
			return p
		}
	}
	t.Fatal("no legal placement for", kind)
	return Cell{}
}

func TestRiverBuildingReturnExactStockForEachEmptyCatalogBuilding(t *testing.T) {
	for _, kind := range []Kind{Barn, Coop, Glass, Mill, Windmill, Stall} {
		t.Run(Catalog[kind].Name, func(t *testing.T) {
			s := New()
			oldStock, oldWood, oldCoins := s.Stock, s.Wood, s.Coins
			oldObjects := append([]Object(nil), s.Objects...)
			p := acquirePlaceForReturn(t, s, kind)
			i := s.Index(p)
			raw, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			epoch := s.structureEpoch
			q, status := s.PreviewBuildingReturn(p)
			if status != BuildingReturnReady || q.Kind() != kind || s.Index(p) != i ||
				s.ReclaimBuilt(p, true) != ReclaimBuilding || s.Stock != oldStock || s.Routes() != "" {
				t.Fatal("preview changed the farm or bypassed the old protected API", status)
			}
			for range 3 {
				if why := s.Place(Object{Kind: kind, Foot: p}, i, false); why != "" {
					t.Fatal("ordinary move preview changed eligibility", why)
				}
			}
			if why := s.Place(Object{Kind: Fence, Foot: s.Objects[0].Door()}, -1, true); why == "" {
				t.Fatal("trying to block a door must fail and roll back")
			}
			after, err := json.Marshal(s)
			if err != nil || string(after) != string(raw) || s.structureEpoch != epoch {
				t.Fatal("preview or denied placement changed state/epoch", err)
			}
			if got := s.CommitBuildingReturn(q); got != BuildingReturnDone {
				t.Fatal("valid quote refused", got)
			}
			want := oldStock
			want[kind]++
			if s.Index(p) >= 0 || s.Stock != want || s.Coins != oldCoins-Catalog[kind].Cost ||
				s.Wood != oldWood || !reflect.DeepEqual(s.Objects, oldObjects) || s.Routes() != "" {
				t.Fatal("return changed another object, stock type, price, materials or route")
			}
			if err := s.Validate(); err != nil {
				t.Fatal(err)
			}
			if why := s.Place(Object{Kind: kind, Foot: p}, -1, true); why != "" {
				t.Fatal("returned item must be placeable", why)
			}
			if s.Stock != oldStock || s.Coins != oldCoins-Catalog[kind].Cost ||
				s.CommitBuildingReturn(q) != BuildingReturnStale || s.Index(p) < 0 {
				t.Fatal("repurchase, duplicate return, or stale identical replacement")
			}
		})
	}
}

func TestRiverBuildingReturnFailsClosedForEveryPayloadAndPinnedBuildings(t *testing.T) {
	for _, tc := range []struct {
		name string
		load func(*Object)
	}{
		{"animal", func(o *Object) { o.Herd = []Animal{{ID: 1}} }},
		{"stored animal output", func(o *Object) { o.Herd = []Animal{{Goods: 3}} }},
		{"feed", func(o *Object) { o.Feed = 1 }},
		{"legacy output", func(o *Object) { o.LegacyGoods = 1 }},
		{"stored", func(o *Object) { o.Stored = 1 }},
		{"work", func(o *Object) { o.Work = 1 }},
		{"level", func(o *Object) { o.Level = 1 }},
		{"negative nonzero", func(o *Object) { o.Level = -1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			p := acquirePlaceForReturn(t, s, Barn)
			i := s.Index(p)
			s.Objects[i].Herd = []Animal{}
			q, status := s.PreviewBuildingReturn(p)
			if status != BuildingReturnReady {
				t.Fatal("empty allocated herd does not carry payload", status)
			}
			tc.load(&s.Objects[i])
			if _, status := s.PreviewBuildingReturn(p); status != BuildingReturnHasPayload {
				t.Fatal("loaded building yielded a quote", status)
			}
			old, epoch, stock := s.Objects[i], s.structureEpoch, s.Stock
			if s.CommitBuildingReturn(q) != BuildingReturnHasPayload || s.Index(p) != i || s.Stock != stock ||
				s.structureEpoch != epoch || !reflect.DeepEqual(s.Objects[i], old) {
				t.Fatal("payload acquired after preview was not left intact")
			}
		})
	}
	s := New()
	for _, i := range []int{0, 1, 2} {
		q, status := s.PreviewBuildingReturn(s.Objects[i].Foot)
		if status != BuildingReturnProtected || s.CommitBuildingReturn(q) != BuildingReturnStale {
			t.Fatal("pinned building became a returnable quote", i, status)
		}
	}
	// Invalid in-memory data cannot bypass protected starter slots by
	// presenting a different catalog kind under the occupied core tile.
	s.Objects[0].Kind = Stall
	if _, status := s.PreviewBuildingReturn(s.Objects[0].Foot); status != BuildingReturnProtected {
		t.Fatal("reserved core slot accepted a quote despite its changed kind", status)
	}
}

func TestRiverBuildingReturnRejectsFullStockForeignFarmAndMovedTarget(t *testing.T) {
	s := New()
	p := acquirePlaceForReturn(t, s, Stall)
	q, status := s.PreviewBuildingReturn(p)
	if status != BuildingReturnReady {
		t.Fatal("missing quote", status)
	}
	s.Stock[Stall] = int(^uint(0) >> 1)
	if _, status := s.PreviewBuildingReturn(p); status != BuildingReturnStockFull {
		t.Fatal("stock overflow preview", status)
	}
	if s.CommitBuildingReturn(q) != BuildingReturnStockFull || s.Index(p) < 0 || s.Stock[Stall] != int(^uint(0)>>1) {
		t.Fatal("stock overflow caused mutation")
	}
	s.Stock[Stall] = 0
	other := New()
	pp := acquirePlaceForReturn(t, other, Stall)
	if pp != p || other.CommitBuildingReturn(q) != BuildingReturnStale || other.Index(pp) < 0 {
		t.Fatal("quote could target a different farm")
	}
	s.Player = p.Add(1, 0).Center()
	if s.CommitBuildingReturn(q) != BuildingReturnStale {
		t.Fatal("quote kept authority after moving player")
	}
	q, status = s.PreviewBuildingReturn(p)
	if status != BuildingReturnReady {
		t.Fatal(status)
	}
	i := s.Index(p)
	var otherFoot Cell
	found := false
	for row := 54; row < 76 && !found; row++ {
		for col := 77; col < 117; col++ {
			c := At(row, col)
			if c != p && !s.Objects[i].Covers(c) && s.Place(Object{Kind: Stall, Foot: c}, i, false) == "" {
				otherFoot, found = c, true
				break
			}
		}
	}
	if !found {
		t.Fatal("missing new legal site")
	}
	if why := s.Place(Object{Kind: Stall, Foot: otherFoot}, i, true); why != "" {
		t.Fatal(why)
	}
	if s.CommitBuildingReturn(q) != BuildingReturnStale || s.Index(otherFoot) != i || s.Stock[Stall] != 0 {
		t.Fatal("stale quote removed or stocked a moved building")
	}
}

func TestRiverBuildingReturnPreservesPaidPenUpgradeAndID(t *testing.T) {
	for _, level := range []int{2, 3} {
		t.Run(fmt.Sprint(level), func(t *testing.T) {
			s := New()
			p := acquirePlaceForReturn(t, s, Barn)
			i := s.Index(p)
			q, status := s.PreviewBuildingReturn(p)
			if status != BuildingReturnReady {
				t.Fatal(status)
			}
			s.NextPenID = 1
			s.Version = PenSaveVersion
			s.Objects[i].Pen = &PenMeta{ID: 1, Schema: PenMetaSchema, Mode: PenCustom, Level: level}
			before := penActionBytes(t, s)
			if _, status = s.PreviewBuildingReturn(p); status != BuildingReturnHasPayload {
				t.Fatal("empty upgraded pen could be returned", status)
			}
			if s.BuildingReturnStillTarget(q) || s.CommitBuildingReturn(q) != BuildingReturnHasPayload || !bytes.Equal(before, penActionBytes(t, s)) {
				t.Fatal("old quote destroyed upgrade, stock or ID")
			}
		})
	}
	s := New()
	p := acquirePlaceForReturn(t, s, Coop)
	i := s.Index(p)
	s.NextPenID = 17
	s.Version = PenSaveVersion
	s.Objects[i].Pen = &PenMeta{ID: 17, Schema: PenMetaSchema, Mode: PenStandard, Level: 1}
	q, status := s.PreviewBuildingReturn(p)
	stock := s.Stock[Coop]
	if status != BuildingReturnReady || s.CommitBuildingReturn(q) != BuildingReturnDone || s.Stock[Coop] != stock+1 || s.NextPenID != 17 || s.Version != PenSaveVersion {
		t.Fatal("empty tier-one identity was not retired correctly", status)
	}
}
