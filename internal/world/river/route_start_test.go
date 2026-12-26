package river

import (
	"cozyfarm.local/golang/internal/world"
	"testing"
)

func TestFarmRoutesOffCenterCoopRail(t *testing.T) {
	s := New()
	s.Stock[Coop]++
	if why := s.Place(Object{Kind: Coop, Foot: At(52, 114)}, -1, true); why != "" {
		t.Fatalf("place repro coop: %s", why)
	}
	// Real QA F5 repro at the top-right edge of the newly placed coop.
	s.Player = world.Vec{X: 1874.84, Y: 767.11}
	player := s.Player
	if !s.Fits(player) {
		t.Fatal("fixture must be a legal continuous player position")
	}
	cell := Locate(player)
	for _, d := range [...]Cell{{0, 0}, {0, 1}, {0, -1}, {1, 0}, {-1, 0}} {
		if s.routeEdge(player, cell.Add(d.Row, d.Col).Center()) {
			t.Fatal("fixture no longer needs off-center bridge")
		}
	}
	if got := s.Routes(); got != "" {
		t.Fatalf("legal off-center starting point cannot reach house: %s", got)
	}
	if got := s.farmRoutes(player, true); got != "" {
		t.Fatalf("portal/placement gate: %s", got)
	}
	if s.Player != player {
		t.Fatal("route validation teleported the player")
	}
	// Movement proves the actual narrow westward escape exists; no teleport.
	s.Move(-1.75, 0)
	s.Move(-1.75, 0)
	if s.Player.X >= player.X || !s.Fits(s.Player) || s.Routes() != "" {
		t.Fatal("expected real swept west escape", s.Player)
	}
}

func TestFarmRouteLocalSeedsDoNotCrossClosedFence(t *testing.T) {
	// Exact closed fence ring, no open gate: inject as a corrupt/test fixture.
	// The player fits inside, but no real path to the other side is legal.
	s := New()
	center := At(38, 100)
	// Remove incidental natural decor in the 5x5 area so only fence geometry matters.
	for i := len(s.Objects) - 1; i >= 3; i-- {
		o := s.Objects[i]
		if abs(o.Foot.Row-center.Row) <= 3 && abs(o.Foot.Col-center.Col) <= 3 && o.Kind.Natural() {
			s.detachObject(i)
		}
	}
	for dr := -1; dr <= 1; dr++ {
		for dc := -1; dc <= 1; dc++ {
			if dr == 0 && dc == 0 {
				continue
			}
			p := center.Add(dr, dc)
			if s.Index(p) >= 0 || Land(p) != Grass {
				t.Fatalf("fixture ring conflicts at %v", p)
			}
			s.Objects = append(s.Objects, Object{Kind: Fence, Foot: p})
			s.mark(len(s.Objects) - 1)
		}
	}
	s.Player = center.Center().Add(world.Vec{X: 1.25, Y: 2.5})
	player := s.Player
	if !s.Fits(player) {
		t.Fatal("closed ring interior must fit")
	}
	seeds := map[Cell]bool{}
	s.localFarmRouteSeeds(player, func(from world.Vec, p Cell) {
		if p.Valid() && s.routeEdge(from, p.Center()) {
			seeds[p] = true
		}
	})
	if !seeds[center] {
		t.Fatal("expected at least one interior center")
	}
	for p := range seeds {
		if p != center {
			t.Fatalf("crossed a closed rail: %v", p)
		}
	}
	if got := s.Routes(); got != "Chặn lối vào: "+Catalog[House].Name {
		t.Fatalf("closed fence must still fail route check: %s", got)
	}
	if s.Player != player {
		t.Fatal("negative route check changed player")
	}
}
