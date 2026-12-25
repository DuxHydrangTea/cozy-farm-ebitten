package river

import (
	"image"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func findSurface(t *testing.T, s *State, id string) SurfaceResource {
	t.Helper()
	n, ok := s.surfaceResource(id)
	if !ok {
		t.Fatalf("missing %s", id)
	}
	return n
}

func TestSurfaceResourceSitesAndGround(t *testing.T) {
	s := New()
	count := 0
	for n := range s.SurfaceResources {
		count++
		if s.surfaceOccupied(n.Ground) || s.Fits(n.Anchor.Center()) || s.CanCultivate(n.Anchor) ||
			farmPortalReserved(n.Anchor) || Land(n.Anchor) != Grass {
			t.Fatalf("site under terrain/prop/crop or wrong solid shape: %+v", n)
		}
		// Check path from the real starter, not a simulated teleport to a
		// place next to the node that might be walled off.
		q := []Cell{StarterPosition()}
		seen := map[Cell]bool{q[0]: true}
		found := false
		for i := 0; i < len(q) && !found; i++ {
			p := q[i]
			if world.Dist2(p.Center(), n.Anchor.Center()) <= surfaceReach*surfaceReach {
				start := s.Player
				s.Player = p.Center()
				found = s.SurfaceTarget(n) == Ready
				s.Player = start
			}
			for _, delta := range [...]Cell{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				next := p.Add(delta.Row, delta.Col)
				if next.Valid() && !seen[next] && s.routeEdge(p.Center(), next.Center()) {
					seen[next] = true
					q = append(q, next)
				}
			}
		}
		if !found {
			t.Fatalf("site not reachable from starter: %+v", n)
		}
		p := n.Anchor.Center().Add(world.Vec{Y: -6})
		if !s.Fits(p) {
			t.Fatalf("upper sprite pixels should not block feet at %v", p)
		}
	}
	if count != 4 || s.Routes() != "" {
		t.Fatalf("unexpected sites/access: %d %s", count, s.Routes())
	}
}

func TestSurfaceStrikeAtomicAndObstructed(t *testing.T) {
	s := New()
	n := findSurface(t, s, "yard.ore.south")
	if got, event := s.StrikeSurface(n); got != ResourceHitInvalid || event.Sequence != 0 {
		t.Fatal("mined from too far away")
	}
	// Approach from south across an intervening actual fence collider.
	p := n.Anchor.Add(1, 0)
	s.Player = n.Anchor.Add(2, 0).Center()
	s.Stock[Fence] = 1
	if why := s.Place(Object{Kind: Fence, Foot: p}, -1, true); why != "" {
		t.Fatal(why)
	}
	if got, _ := s.StrikeSurface(n); got != ResourceHitInvalid {
		t.Fatal("mined through fence")
	}
	if !s.Remove(s.Index(p)) {
		t.Fatal("remove test fence")
	}
	s.Player = p.Center()
	for remaining := n.Hits; remaining > 1; remaining-- {
		hit, event := s.StrikeSurface(n)
		if hit != ResourceHitDamaged || event.Sequence != 0 || s.Economy.TransactionSeq != 0 {
			t.Fatal(hit, event)
		}
		if replay, _ := s.StrikeSurface(n); replay != ResourceHitInvalid {
			t.Fatal("old hit snapshot replayed")
		}
		n = findSurface(t, s, n.ID)
	}
	s.Economy.Bag = map[FarmItem]int{RationItem: BagSlots * StackLimit}
	if s.SurfaceTarget(n) != BagFull {
		t.Fatal("target not identified as bag full")
	}
	if hit, event := s.StrikeSurface(n); hit != ResourceHitRewardBlocked || event.Sequence != 0 || s.Economy.TransactionSeq != 0 || findSurface(t, s, n.ID) != n {
		t.Fatal("failed grant depleted node or emitted event", hit, event)
	}
	s.Economy.Bag[RationItem] -= StackLimit
	hit, event := s.StrikeSurface(n)
	if hit != ResourceHitDepleted || event.Sequence != 1 || event.Transaction.EventKind != EventItemObtained ||
		event.Transaction.SourceID != n.ID || s.BagQty(OreItem) != n.Quantity || s.Wood != 12 || !s.Fits(n.Anchor.Center()) {
		t.Fatal("B0 grant, ledger, depletion or collision wrong", hit, event, s.BagQty(OreItem), s.Wood)
	}
	if duplicate, _ := s.StrikeSurface(n); duplicate != ResourceHitInvalid || s.Economy.TransactionSeq != 1 {
		t.Fatal("depleted node rewarded twice")
	}
}

func TestSurfaceDawnPlayersAndDenseParity(t *testing.T) {
	for _, variant := range []string{"normal dawn", "dense overnight", "town dawn", "walk-off retry", "shifted prop"} {
		t.Run(variant, func(t *testing.T) {
			s := New()
			n := findSurface(t, s, "yard.ore.south")
			s.ResourceNodeDeltas = []ResourceNodeState{{ID: n.ID, RespawnDay: 2}}
			dawn := 360 + 2*Day
			s.Minutes = dawn - 1
			cutoff := 1
			switch variant {
			case "dense overnight":
				// The actual dense path is chosen at 64 fields and >=60 min.
				for i := 0; len(s.Fields) < 64; i++ {
					p := From(i)
					if s.CanCultivate(p) {
						s.Fields[i] = Plot{Moist: 80}
					}
				}
				s.Minutes, cutoff = dawn-480, 480
			case "town dawn":
				s.TownVisit = &TownVisit{FarmReturn: StarterPosition().Center()}
				s.Player = n.Anchor.Center()
			case "walk-off retry":
				// Player only reaches the leading edge of the footprint.
				s.Player = world.Vec{X: float64(n.Ground.Min.X - 3), Y: float64(n.Ground.Min.Y + 1)}
			case "shifted prop":
				s.Stock[Bloom] = 1
				p := n.Anchor.Add(0, -1)
				if why := s.Place(Object{Kind: Bloom, Foot: p, SubCol: 3}, -1, true); why != "" {
					t.Fatal(why)
				}
				if !s.surfaceOccupied(n.Ground) || surfaceCellRect(p).Overlaps(n.Ground) {
					t.Fatal("fixture does not isolate a shifted neighboring footprint")
				}
			}
			s.Advance(cutoff)
			if s.Minutes != dawn || s.Economy.LastPaidDay != 2 {
				t.Fatal("wrong dawn")
			}
			held := variant == "walk-off retry" || variant == "shifted prop"
			if (findSurface(t, s, n.ID).Remaining == 0) != held {
				t.Fatal("incorrect dawn respawn")
			}
			if held {
				if variant == "shifted prop" && !s.Remove(s.Index(n.Anchor.Add(0, -1))) {
					t.Fatal("remove test prop")
				}
				s.Move(-24, 0)
				if findSurface(t, s, n.ID).Remaining != n.Hits || s.Economy.TransactionSeq != 0 || s.BagQty(n.Item) != 0 {
					t.Fatal("node did not respawn once blocker cleared")
				}
			}
		})
	}
}

func TestSurfacePlaceAndFieldOccupancy(t *testing.T) {
	s := New()
	n := findSurface(t, s, "yard.ore.south")
	o := Object{Kind: Bloom, Foot: n.Anchor.Add(0, -1), SubCol: 3}
	s.Stock[Bloom] = 1
	for _, commit := range []bool{false, true} {
		if why := s.Place(o, -1, commit); why != "Trùng điểm khai thác" || s.Stock[Bloom] != 1 || s.Index(o.Foot) >= 0 {
			t.Fatal(why, "overlapping decoration mutated farm")
		}
	}
	s.ResourceNodeDeltas = []ResourceNodeState{{ID: n.ID, RespawnDay: 1}}
	s.Fields[n.Anchor.ID()] = Plot{Moist: 75, Planted: true, Crop: CropWheat, Growth: .4}
	s.Advance(Day)
	if findSurface(t, s, n.ID).Remaining != 0 || s.Fields[n.Anchor.ID()].Crop != CropWheat || !s.Fields[n.Anchor.ID()].Planted {
		t.Fatal("respawn changed an occupying crop")
	}
	// Crop occupancy reserves the whole plot cell, not the seed sprite.
	if !s.surfaceOccupied(image.Rect(n.Ground.Max.X, n.Ground.Min.Y, n.Ground.Max.X+1, n.Ground.Max.Y)) {
		t.Fatal("crop reserves its whole cell")
	}
	delete(s.Fields, n.Anchor.ID())
	s.Move(1, 0)
	if findSurface(t, s, n.ID).Remaining != n.Hits {
		t.Fatal("freed crop footprint still blocked")
	}
}
