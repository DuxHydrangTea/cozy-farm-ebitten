package river

import (
	"cozyfarm.local/golang/internal/world"
	"testing"
)

func TestXP01HarvestCatalogAndQuantityIndependence(t *testing.T) {
	want := [...]int64{9, 10, 8, 10, 11, 13, 8, 9, 9, 9, 10, 10, 10, 11, 11, 9, 10, 9, 8, 9, 10, 13, 11, 24, 24, 24, 24, 11}
	p, d := At(59, 94), At(1, 0)
	for _, c := range Crops() {
		t.Run(c.Name(), func(t *testing.T) {
			for _, unit := range []bool{false, true} {
				s := New()
				if unit {
					activateUnitFixture(s)
				}
				s.Economy.Bag = map[FarmItem]int{}
				s.Fields[p.ID()] = Plot{Planted: true, Crop: c, Growth: 1}
				item := ProduceItem(c)
				qty := s.ItemYield(item)
				if s.Use(Reap, p, d, 0) != 1 || s.TotalXP != want[c] || s.BagQty(item) != qty {
					t.Fatalf("crop %v unit=%v: XP=%d qty=%d, want %d/%d", c, unit, s.TotalXP, s.BagQty(item), want[c], qty)
				}
				if s.Use(Reap, p, d, 0) != 0 || s.TotalXP != want[c] {
					t.Fatal("repeat awarded")
				}
			}
		})
	}
}

func TestXP01HarvestCycleAndRejectedActions(t *testing.T) {
	s := New()
	activateUnitFixture(s)
	// All crop timers accelerated in this isolated fixture: XP uses normal catalog,
	// not the QA speed multiplier, current growth, or number of harvested goods.
	rules := DefaultRealtimeProductionRules()
	rules.CropMinutes[CropApple], rules.OrchardRegrowMinutes[CropApple] = 1, 1
	rules.CropMinutes[CropWheat] = 1
	s.RealtimeRules = &rules
	p, d := At(59, 94), At(1, 0)
	s.Economy.Bag = map[FarmItem]int{RationItem: BagSlots * StackLimit}
	s.Fields[p.ID()] = Plot{Planted: true, Crop: CropApple, Growth: 1, Moist: 100}
	if s.Use(Reap, p, d, 0) != 0 || s.TotalXP != 0 || s.Fields[p.ID()].Growth != 1 {
		t.Fatal("failed collection awarded XP")
	}
	s.Economy.Bag = map[FarmItem]int{}
	if s.Use(Reap, p, d, 0) != 1 || s.TotalXP != 24 || !s.Fields[p.ID()].OrchardPicked {
		t.Fatal("first orchard harvest", s.TotalXP, s.Fields[p.ID()])
	}
	f := s.Fields[p.ID()]
	f.Growth = 1
	s.Fields[p.ID()] = f
	if s.Use(Reap, p, d, 0) != 1 || s.TotalXP != 35 {
		t.Fatal("regrow did not earn canonical 7h award", s.TotalXP)
	}
	q := At(59, 95)
	s.Fields[q.ID()] = Plot{Planted: true, Crop: CropWheat, Growth: .5, Moist: 50}
	if s.Use(Reap, q, d, 0) != 0 || s.Use(Pour, q, d, 0) != 1 || s.Use(Clear, q, d, 0) != 1 || s.TotalXP != 35 {
		t.Fatal("immature harvest/water/clear awarded", s.TotalXP)
	}
	s.Advance(1)
	if s.TotalXP != 35 {
		t.Fatal("passive clock award")
	}
	for i := 0; i < 9; i++ {
		s.Fields[q.ID()] = Plot{Planted: true, Crop: CropWheat, Growth: 1}
		if s.Use(Reap, q, d, 0) != 1 {
			t.Fatal("valid crop", i)
		}
	}
	if s.TotalXP != 35+9*9 || s.BagQty(ProduceItem(CropWheat)) != 900 {
		t.Fatal("repeated equivalent plot rewards", s.TotalXP)
	}
}

func TestXP01ResourceDepletionOnly(t *testing.T) {
	for _, id := range []string{"yard.stone.west", "yard.ore.south"} {
		t.Run(id, func(t *testing.T) {
			s := New()
			n := findSurface(t, s, id)
			s.Player = n.Anchor.Center().Add(world.Vec{X: 80})
			if h, _ := s.StrikeSurface(n); h != ResourceHitInvalid || s.TotalXP != 0 {
				t.Fatal("remote node")
			}
			for _, d := range []Cell{At(1, 0), At(-1, 0), At(0, 1), At(0, -1)} {
				s.Player = n.Anchor.Add(d.Row, d.Col).Center()
				if s.SurfaceTarget(n) == Ready {
					break
				}
			}
			if s.SurfaceTarget(n) != Ready {
				t.Fatal("no reachable node")
			}
			for n.Remaining > 1 {
				if h, _ := s.StrikeSurface(n); h != ResourceHitDamaged || s.TotalXP != 0 {
					t.Fatal("damage awarded XP")
				}
				if h, _ := s.StrikeSurface(n); h != ResourceHitInvalid || s.TotalXP != 0 {
					t.Fatal("stale strike awarded XP")
				}
				n = findSurface(t, s, id)
			}
			s.Economy.Bag = map[FarmItem]int{RationItem: BagSlots * StackLimit}
			if h, _ := s.StrikeSurface(n); h != ResourceHitRewardBlocked || s.TotalXP != 0 {
				t.Fatal("blocked reward", h)
			}
			s.Economy.Bag = map[FarmItem]int{}
			if h, _ := s.StrikeSurface(n); h != ResourceHitDepleted || s.TotalXP != 3 || s.BagQty(n.Item) != n.Quantity {
				t.Fatal("depletion not awarded", h, s.TotalXP)
			}
			if h, _ := s.StrikeSurface(n); h != ResourceHitInvalid || s.TotalXP != 3 {
				t.Fatal("repeat depletion")
			}
		})
	}
}

func TestXP01TreeFellingNotStrikesOrPickup(t *testing.T) {
	s, o := startWood(t, "tree.oak")
	s.Player = o.Door().Center()
	for i := 0; i < 3; i++ {
		if s.Use(Clear, o.Foot, At(0, 1), 0) != 1 {
			t.Fatal("strike", i)
		}
		want := int64(0)
		if i == 2 {
			want = 4
		}
		if s.TotalXP != want {
			t.Fatal(i, s.TotalXP)
		}
	}
	if s.Use(Clear, o.Foot, At(0, 1), 0) != 0 || s.TotalXP != 4 || len(s.WoodDrops) == 0 {
		t.Fatal("repeat/no yield")
	}
	s.Player = o.Anchor()
	for range 70 {
		s.StepWoodDrops()
	}
	if len(s.WoodDrops) != 0 || s.TotalXP != 4 {
		t.Fatal("pickup duplicated XP")
	}
	other, tree := startWood(t, "tree.oak")
	if !other.Remove(other.Index(tree.Foot)) || other.TotalXP != 0 || len(other.WoodDrops) != 0 {
		t.Fatal("cleanup awarded wood XP")
	}
}

func TestXP01PlantedTreeReturnYoungAndMature(t *testing.T) {
	s := cleanPastureFixture(t)
	forestryVisit(t, s)
	forestryAction(t, s, TreeActionRequest{Action: TreeBuy, Species: "tree.oak", Quantity: 3})
	forestryLeave(t, s)
	place := TreeActionRequest{Action: TreePlace, Species: "tree.oak"}
	place.ToCell = forestrySpot(t, s, place)
	v := forestryAction(t, s, place).Tree
	forestryAction(t, s, TreeActionRequest{Action: TreeReturn, TreeID: v.ID, FromCell: v.Cell})
	if s.TotalXP != 0 {
		t.Fatal("buy/place/return awarded")
	}
	place.ToCell = forestrySpot(t, s, place)
	v = forestryAction(t, s, place).Tree
	forestryNear(t, s, v.Cell)
	if s.Use(Clear, v.Cell, At(-1, 0), 0) != 1 || s.TotalXP != 0 || len(s.WoodDrops) != 0 {
		t.Fatal("young tree awarded")
	}
	place.ToCell = forestrySpot(t, s, place)
	v = forestryAction(t, s, place).Tree
	s.Advance(v.MatureDawn*Day + 360 - s.Minutes)
	if s.TotalXP != 0 {
		t.Fatal("growth awarded")
	}
	forestryNear(t, s, v.Cell)
	for i := 1; i <= 3; i++ {
		if s.Use(Clear, v.Cell, At(-1, 0), 0) != 1 {
			t.Fatal("planted strike", i)
		}
		if i < 3 && s.TotalXP != 0 {
			t.Fatal("premature award")
		}
	}
	if s.TotalXP != 4 || len(s.WoodDrops) == 0 {
		t.Fatal("mature yield", s.TotalXP)
	}
}

func TestXP01FishingOnlySecuredCatch(t *testing.T) {
	spot := fishingStateSpot(t, FishingLakePier)
	s := fishingStateWithSeed(t, spot, 360, 0, 1234)
	p := fishingStateCatch(t, s, spot, 0)
	if s.TotalXP != 0 {
		t.Fatal("cast/land XP")
	}
	s.Economy.Bag = map[FarmItem]int{RationItem: BagSlots * StackLimit}
	if _, err := s.FishingClaim(p.CastID); err == nil || s.TotalXP != 0 || s.Fishing.Progress.Pending == nil {
		t.Fatal("blocked claim awarded", err)
	}
	s.Economy.Bag = map[FarmItem]int{}
	if _, err := s.FishingClaim(p.CastID); err != nil || s.TotalXP != 6 || s.Fishing.Progress.Pending != nil {
		t.Fatal("catch not awarded", err, s.TotalXP)
	}
	if _, err := s.FishingClaim(p.CastID); err == nil || s.TotalXP != 6 {
		t.Fatal("duplicate catch")
	}
	other := fishingStateWithSeed(t, spot, 360, 0, 1234)
	p = fishingStateCatch(t, other, spot, 0)
	if ok, err := other.FishingRelease(p.CastID, true); !ok || err != nil || other.TotalXP != 0 {
		t.Fatal("release awarded", err)
	}
}
