package river

import (
	c "cozyfarm.local/golang/content/river"
	"testing"
)

func TestCommunityGardenQAOldSavePositionAndRoutes(t *testing.T) {
	live := c.Active()
	base, err := c.CommunityGardenLegacyQARegistry(live)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Activate(base); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Activate(live); err != nil {
			t.Error(err)
		}
	})
	qa, err := c.CommunityGardenQARegistry(base)
	if err != nil {
		t.Fatal(err)
	}
	safe := New()
	enterVillage(t, safe)
	safe.Player = At(4, 43).Center()
	blocked := New()
	enterVillage(t, blocked)
	blocked.Player = At(2, 37).Center()
	if !townCanReturn(safe.Player) || !townCanReturn(blocked.Player) {
		t.Fatal("baseline invalid")
	}
	sb, bb := townBytes(t, safe), townBytes(t, blocked)
	if err = c.Activate(qa); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Activate(base); err != nil {
			t.Error(err)
		}
	})
	// The crate actually overlaps the old sole at [2,37], safe board stance does not.
	if townSweep(blocked.Player, blocked.Player) {
		t.Fatal("test fixture not blocked")
	}
	a, b := townRead(t, sb), townRead(t, bb)
	if a.Player != safe.Player || a.Coins != safe.Coins || a.Minutes != safe.Minutes || a.TownVisit.FarmReturn != safe.TownVisit.FarmReturn || a.TownVisit.Content != qa.Digest() {
		t.Fatal("valid position changed")
	}
	if b.Player != townCell(qa.Town.Portal.TownArrival).Center() || b.Coins != blocked.Coins || b.Minutes != blocked.Minutes || b.TownVisit.FarmReturn != blocked.TownVisit.FarmReturn {
		t.Fatal("overlap failed safe landing")
	}
	for _, path := range [][][2]int{{{13, 37}, {12, 37}, {12, 36}, {4, 36}, {4, 43}}, {{13, 51}, {2, 51}, {2, 44}, {4, 44}}, {{4, 36}, {4, 44}}, {{1, 39}, {4, 39}}} {
		for i := 1; i < len(path); i++ {
			x, y := townCell(path[i-1]).Center(), townCell(path[i]).Center()
			if !townSweep(x, y) || !townSweep(y, x) {
				t.Fatal("blocked two-way route", path)
			}
		}
	}
	if a.NearbyVenue() != c.CommunityGardenBoardFixtureID || a.NearbyTownService() != "talk" {
		t.Fatal("board stance unreachable")
	}
	a.Player = At(2, 43).Center()
	if a.NearbyVenue() == c.CommunityGardenBoardFixtureID {
		t.Fatal("board opened from rear")
	}
}

// The new public landmark can be followed entirely on authored paving from
// the actual town arrival. BFS chooses the route; movement then traverses
// each real edge with normal State.Move, without teleporting.
func TestCommunityGardenActualPavedWalk(t *testing.T) {
	s := New()
	enterVillage(t, s)
	town := &c.Active().Town
	pin, approach, ok := c.CommunityGardenLandmark(town)
	if !ok {
		t.Fatal("missing published board")
	}
	start, goal := Locate(s.Player), townCell(pin.Cell)
	route := []Cell{start}
	prev := map[Cell]Cell{start: start}
	for i := 0; i < len(route); i++ {
		p := route[i]
		if p == goal {
			break
		}
		for _, d := range [...]Cell{{-1, 0}, {0, 1}, {1, 0}, {0, -1}} {
			q := p.Add(d.Row, d.Col)
			if _, seen := prev[q]; seen || town.GroundAt(q.Row, q.Col) == "grass" || !townSweep(p.Center(), q.Center()) {
				continue
			}
			prev[q] = p
			route = append(route, q)
		}
	}
	if _, ok = prev[goal]; !ok {
		t.Fatal("no real paved path to F4 pin")
	}
	var path []Cell
	for p := goal; p != start; p = prev[p] {
		path = append(path, p)
	}
	for i := len(path) - 1; i >= 0; i-- {
		goal := path[i].Center()
		for s.Player != goal {
			dx, dy := goal.X-s.Player.X, goal.Y-s.Player.Y
			before := s.Player
			s.Move(max(-2., min(2., dx)), max(-2., min(2., dy)))
			if s.Player == before {
				t.Fatal("actual paved walk blocked", path[i])
			}
		}
	}
	p := townCell(approach).Center()
	s.Move(p.X-s.Player.X, p.Y-s.Player.Y)
	if s.Player != p || !s.CommunityGardenView().NearBoard || s.NearbyVenue() != GardenBoardID {
		t.Fatal("F4 pin-to-board path failed")
	}
	t.Logf("real paved route %d cell edges plus board approach", len(path))
}
