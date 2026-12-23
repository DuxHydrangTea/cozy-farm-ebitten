package river

import (
	rivercontent "cozyfarm.local/golang/content/river"
	"testing"
)

// Independent four-neighbour route. Use actual Move() for each step, not a
// teleport or a nearest-venue lookup from an assumed map coordinate.
func walkTownTo(t *testing.T, s *State, goal Cell) {
	t.Helper()
	w, h := TownDimensions()
	src := Locate(s.Player)
	if c := src.Center(); s.Player != c {
		s.Move(c.X-s.Player.X, c.Y-s.Player.Y)
		if s.Player != c {
			t.Fatalf("cannot align walker with starting cell %v", src)
		}
	}
	parent := map[Cell]Cell{src: src}
	queue := []Cell{src}
	for len(queue) > 0 {
		from := queue[0]
		queue = queue[1:]
		if from == goal {
			break
		}
		for _, d := range [...]Cell{{0, 1}, {-1, 0}, {0, -1}, {1, 0}} {
			p := from.Add(d.Row, d.Col)
			if p.Row < 0 || p.Row >= h || p.Col < 0 || p.Col >= w {
				continue
			}
			if _, yes := parent[p]; yes {
				continue
			}
			if !townSweep(from.Center(), p.Center()) {
				continue
			}
			parent[p] = from
			queue = append(queue, p)
		}
	}
	if _, yes := parent[goal]; !yes {
		t.Fatalf("no physical path from %v to %v", src, goal)
	}
	var route []Cell
	for at := goal; at != src; at = parent[at] {
		route = append(route, at)
	}
	for i := len(route) - 1; i >= 0; i-- {
		want := route[i].Center()
		d := want.Sub(s.Player).Scale(1.0 / 8)
		for range 8 {
			s.Move(d.X, d.Y)
		}
		if s.Player != want {
			t.Fatalf("walk stopped at %v en route to %v", s.Player, want)
		}
	}
}

func TestTownEnlargementPhysicalCounterCircuitZeroCoins(t *testing.T) {
	s := New()
	s.Coins = 0
	wheat, seed := ProduceItem(CropWheat), SeedItem(CropWheat)
	s.Economy.Bag[wheat] = 1
	s.Economy.Bag[EggItem] = 1
	if !s.Ship(EggItem, 1) {
		t.Fatal("could not queue one real egg")
	}
	enterVillage(t, s)
	var seedDesk Cell
	beforeTime := s.Minutes
	for _, f := range rivercontent.Active().Town.Fixtures {
		if f.Approach == nil {
			continue
		}
		p := townCell(*f.Approach)
		walkTownTo(t, s, p)
		if s.NearbyVenue() != f.ID || s.NearbyTownService() != f.Service {
			t.Fatal("registered approach cannot activate its own counter", f.ID, p)
		}
		if f.Service == "seed_shop" {
			seedDesk = p
		}
	}
	if seedDesk == (Cell{}) {
		t.Fatal("no seed counter")
	}
	walkTownTo(t, s, seedDesk)
	originalSeeds := s.BagQty(seed)
	if s.BeginTownTrade(TownBuy, seed, 1) != nil || s.Coins != 0 || s.BagQty(seed) != originalSeeds {
		t.Fatal("free seed at zero cash")
	}
	sold := false
	for _, f := range rivercontent.Active().Town.Fixtures {
		if f.Service != "produce_market" {
			continue
		}
		walkTownTo(t, s, townCell(*f.Approach))
		sold = s.CommitTownTrade(s.BeginTownTrade(TownSell, wheat, 1))
		break
	}
	if !sold || s.Coins != wheat.Price() || s.BagQty(wheat) != 0 {
		t.Fatal("zero-cash produce sale did not settle")
	}
	walkTownTo(t, s, seedDesk)
	if !s.CommitTownTrade(s.BeginTownTrade(TownBuy, seed, 1)) || s.Coins != wheat.Price()-SeedPrice(CropWheat) || s.BagQty(seed) != originalSeeds+1 {
		t.Fatal("could not turn sale proceeds into a real seed")
	}
	walkTownTo(t, s, TownExit())
	if !s.TryTravel() || s.InTown() || s.ShipQty(EggItem) != 1 || s.Economy.LatestReceipt != nil || s.Minutes != beforeTime {
		t.Fatal("return changed the queued shipment or advanced the clock")
	}
}
