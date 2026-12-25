package desktop

import (
	"bytes"
	c "cozyfarm.local/golang/content/river"
	fx "cozyfarm.local/golang/internal/testfixture/garden"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"image"
	"reflect"
	"testing"
)

func TestCommunityGardenVisualPhaseIsolation(t *testing.T) {
	live, err := c.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	base, err := c.CommunityGardenLegacyQARegistry(live)
	if err != nil {
		t.Fatal(err)
	}
	qa, err := c.CommunityGardenQARegistry(base)
	if err != nil {
		t.Fatal(err)
	}
	getContacts := func(x *c.TownSpec) []image.Rectangle {
		var out []image.Rectangle
		x.CollisionRects(func(q image.Rectangle) bool { out = append(out, q); return true })
		return out
	}
	contacts := getContacts(&qa.Town)
	for _, tt := range []struct {
		p             r.GardenPhase
		soil, flowers int
	}{{"", 0, 0}, {r.GardenFunding, 2, 0}, {r.GardenConstruction, 8, 0}, {r.GardenCompleted, 8, 3}, {"invalid", 0, 0}} {
		soil, v := gardenVisualLayers(&qa.Town, tt.p)
		if len(soil) != tt.soil || len(v.Fixtures) != len(qa.Town.Fixtures)+tt.flowers || !reflect.DeepEqual(contacts, getContacts(v)) {
			t.Fatal("phase geometry changed", tt)
		}
		for _, f := range append(soil, v.Fixtures[len(qa.Town.Fixtures):]...) {
			if f.Cell[0] == 4 || f.Cell[1] == 39 || f.Solid != [4]int{} || f.Approach != nil {
				t.Fatal("overlay obstructs clear lanes", f)
			}
		}
	}
	if soil, v := gardenVisualLayers(&base.Town, r.GardenCompleted); len(soil) != 0 || v != &base.Town {
		t.Fatal("legacy content false garden")
	}
}
func TestCommunityGardenLegendFitsBothLogicalViewports(t *testing.T) {
	start, spacing, footer := townLegendLayout(12)
	if start < 190 || spacing < 30 || start+11*spacing+31 >= footer || footer+19 >= 621 {
		t.Fatal("12-row legend conflict", start, spacing, footer)
	}
	for _, viewport := range [][2]int{{960, 600}, {1280, 720}} {
		var g riverGame
		w, h := g.Layout(viewport[0], viewport[1])
		if w != 1280 || h != 720 {
			t.Fatal("unexpected logical geometry", w, h)
		}
		x, y, _, _, scale := townMapGeometry(128, 40)
		ax, ay := x+44.5*scale, y+4.5*scale
		px, py := townMapPinBox(ax, ay, "4")
		for _, p := range [][2]int{{12, 8}, {25, 44}, {13, 24}, {34, 40}, {12, 13}, {31, 12}, {35, 24}, {24, 55}, {13, 83}, {35, 118}, {32, 118}} {
			key := "G"
			if p == [2]int{32, 118} {
				key = "F"
			}
			bx, by := townMapPinBox(x+(float64(p[1])+.5)*scale, y+(float64(p[0])+.5)*scale, key)
			if px-10 < bx+11 && px+11 > bx-10 && py-11 < by+11 && py+11 > by-11 {
				t.Fatal("garden pin covers old pin", p)
			}
		}
	}
}

// Actual shipped board and real domain phase; no UI simulation or teleport
// after the farm-to-town transition. Draw's snapshot queries are read-only.
func TestCommunityGardenVisualFromActualLifecycle(t *testing.T) {
	g := riverGame{s: r.New()}
	s := g.s
	s.Wood = 20
	s.Coins = 120
	s.Economy.Bag[r.StoneItem] = 8
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 6
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town entry")
	}
	town := &c.Active().Town
	mark, approach, ok := c.CommunityGardenLandmark(town)
	if !ok || mark.Cell != [2]int{4, 44} || approach != [2]int{4, 43} {
		t.Fatal("F4 board destination", mark, approach)
	}
	for i, p := range fx.RouteFromArrival {
		goal := r.At(p[0], p[1]).Center()
		if i == 0 && s.Player != goal {
			t.Fatal("arrival")
		}
		for s.Player != goal {
			dx, dy := goal.X-s.Player.X, goal.Y-s.Player.Y
			dx = max(-2., min(2., dx))
			dy = max(-2., min(2., dy))
			before := s.Player
			s.Move(dx, dy)
			if s.Player == before {
				t.Fatal("route blocked", p)
			}
		}
	}
	if !s.CommunityGardenView().NearBoard || s.NearbyVenue() != r.GardenBoardID {
		t.Fatal("board not accessible")
	}
	check := func(phase r.GardenPhase, n, flowers int) {
		before, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		digest := c.Active().Digest()
		if got := g.gardenPhaseForDraw(); got != phase {
			t.Fatal(got, phase)
		}
		soil, v := gardenVisualLayers(town, g.gardenPhaseForDraw())
		if len(soil) != n || len(v.Fixtures) != len(town.Fixtures)+flowers {
			t.Fatal(phase, "visual recipe")
		}
		after, err := json.Marshal(s)
		if err != nil || !bytes.Equal(before, after) || c.Active().Digest() != digest {
			t.Fatal("draw query mutated state/registry", err)
		}
	}
	check(r.GardenFunding, 2, 0)
	if s.Version != 2 || s.CommunityGarden != nil {
		t.Fatal("draw upgraded save before donation")
	}
	for _, x := range []struct {
		k r.GardenMaterial
		n int
	}{{r.GardenWood, 20}, {r.GardenStone, 8}, {r.GardenWheat, 6}, {r.GardenCoins, 120}} {
		q, err := s.PreviewGardenDonate(x.k, x.n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.CommitGardenDonate(q); err != nil {
			t.Fatal(err)
		}
	}
	check(r.GardenConstruction, 8, 0)
	if s.Version != r.GardenSaveVersion {
		t.Fatal("actual donated progress did not select v5")
	}
	ready := s.CommunityGardenView().ReadyMinute
	s.Advance(ready - s.Minutes)
	check(r.GardenCompleted, 8, 3)
	if !s.CommunityGardenView().InaugurationPending {
		t.Fatal("draw consumed inauguration")
	}
	count := s.BagQty(r.SeedItem(r.CropWheat))
	q, err := s.PreviewGardenClaim()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitGardenClaim(q); err != nil {
		t.Fatal(err)
	}
	if s.BagQty(r.SeedItem(r.CropWheat)) != count+3 {
		t.Fatal("claim not real")
	}
	check(r.GardenCompleted, 8, 3)
}
