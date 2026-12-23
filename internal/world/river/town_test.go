package river

import (
	"bytes"
	rivercontent "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	"encoding/json"
	"image"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func townBytes(t *testing.T, s *State) []byte {
	t.Helper()
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func townRead(t *testing.T, b []byte) *State {
	t.Helper()
	var s State
	if e := json.Unmarshal(b, &s); e != nil {
		t.Fatal(e)
	}
	if e := s.ValidateLoaded(); e != nil {
		t.Fatal(e)
	}
	return &s
}
func enterVillage(t *testing.T, s *State) {
	t.Helper()
	p := FarmTownGate().Center()
	s.Move(0, p.Y-s.Player.Y)
	s.Move(p.X-s.Player.X, 0)
	if s.Player != p || !s.NearTravel() || !s.TryTravel() || !s.InTown() {
		t.Fatalf("could not walk up to registered farm gate: %+v", s.Player)
	}
}
func TestTownSaveTravelAndSingleFarmClock(t *testing.T) {
	s := New()
	b := townBytes(t, s)
	if bytes.Contains(b, []byte("townVisit")) || townRead(t, b).InTown() || s.NearTravel() || s.TryTravel() {
		t.Fatal("old farm unexpectedly entered a town")
	}
	s.Economy.Bag[ProduceItem(CropWheat)] = 1
	if !s.Ship(ProduceItem(CropWheat), 1) {
		t.Fatal("shop setup")
	}
	for i, o := range s.Objects {
		if o.Kind == Barn {
			s.Objects[i].Feed = 1
			break
		}
	}
	plot := At(59, 94).ID()
	f := s.Fields[plot]
	f.Planted = true
	f.Crop = CropWheat
	s.Fields[plot] = f
	twin := townRead(t, townBytes(t, s))
	enterVillage(t, s)
	if s.Minutes != twin.Minutes || s.NearTravel() {
		t.Fatal("travel advanced time or arrived on return trigger")
	}
	s.Move(.625, .375)
	v := s.Player
	reopened := townRead(t, townBytes(t, s))
	if reopened.Version != 2 || !reopened.InTown() || reopened.Player != v || *reopened.TownVisit != *s.TownVisit {
		t.Fatal("town save did not retain exact feet or return")
	}
	reopened.Advance(Day)
	twin.Advance(Day)
	if reopened.Coins != 106 || reopened.Economy.LastPayment != 6 || reopened.Fields[plot].Growth <= 0 {
		t.Fatal("away simulation did not settle a single real farm day")
	}
	exit := TownExit().Center()
	reopened.Move(exit.X-reopened.Player.X, 0)
	reopened.Move(0, exit.Y-reopened.Player.Y)
	if reopened.Player != exit || !reopened.TryTravel() || reopened.InTown() || reopened.Version != 1 {
		t.Fatal("could not walk back from town", reopened.Player)
	}
	twin.Player = townCell(rivercontent.Active().Town.Portal.FarmArrival).Center()
	if !bytes.Equal(townBytes(t, twin), townBytes(t, reopened)) {
		t.Fatal("round trip diverged from the farm clock, fields, livestock, wallet, shipping, or return anchor")
	}
}

func TestTownFootingAndVenueApproach(t *testing.T) {
	s := New()
	enterVillage(t, s)
	td := &rivercontent.Active().Town
	for _, f := range td.Fixtures {
		if f.Approach == nil {
			continue
		}
		s.Player = townCell(*f.Approach).Center()
		if !s.Fits(s.Player) || s.NearbyVenue() != f.ID || s.NearbyTownService() != f.Service {
			t.Fatalf("front of %s inaccessible", f.ID)
		}
		b := f.Solid
		a := townCell(f.Cell).Center()
		back := world.Vec{X: a.X, Y: a.Y + float64(b[1]) - 3}
		s.Player = back
		if s.NearbyVenue() == f.ID {
			t.Fatalf("%s accepted interaction at back", f.ID)
		}
		// Both endpoints are clear; a single movement cannot tunnel over the actual wall.
		front := townCell(*f.Approach).Center()
		if back.X == front.X && s.Fits(back) {
			s.Move(0, front.Y-back.Y)
			if s.Player != back {
				t.Fatal("jumped over building", f.ID)
			}
		}
	}
	for _, n := range td.Residents {
		s.Player = townCell(n.Cell).Center()
		if !s.Fits(s.Player) || s.NearbyResident() != n.ID || n.Venue != "" && s.NearbyVenue() != n.Venue {
			t.Fatal("keeper blocks contact or lost front-counter service", n.ID)
		}
	}
	checked := 0
	TownCollisionRects(func(b image.Rectangle) bool {
		q := world.Vec{X: float64(b.Min.X+b.Max.X) / 2, Y: float64(b.Min.Y+b.Max.Y) / 2}
		if s.Fits(q) {
			t.Fatalf("F8 shows a wall the player can stand on: %v", b)
		}
		checked++
		return true
	})
	if checked == 0 {
		t.Fatal("empty town debug geometry")
	}
	start := s.Player
	s.Move(math.NaN(), 0)
	if s.Player != start || s.Fits(world.Vec{X: -1, Y: 20}) {
		t.Fatal("outside town bounds")
	}
}

func TestTownRefusesFarmActionsAndInvalidSaves(t *testing.T) {
	s := New()
	enterVillage(t, s)
	origin := s.Player
	base := townBytes(t, s)
	var pen int
	for i, o := range s.Objects {
		if o.Kind == Coop {
			pen = i
			break
		}
	}
	p := At(59, 94)
	if s.Use(Pour, p, At(1, 0), 0) != 0 || s.Interact(s.Objects[0].Foot) != "" || s.Remove(len(s.Objects)-1) || s.ReclaimBuilt(s.Objects[4].Foot, true) != ReclaimNoTarget || s.Place(Object{Kind: Fence, Foot: At(70, 98)}, -1, true) == "" || s.FeedPen(pen) != 0 || s.BuyAnimal(pen) || s.Ship(ProduceItem(CropWheat), 1) {
		t.Fatal("remote farm mutation accepted")
	}
	if !bytes.Equal(base, townBytes(t, s)) {
		t.Fatal("town input changed underlying farm")
	}
	rejected := func(fn func(*State)) {
		t.Helper()
		x := townRead(t, base)
		fn(x)
		v := x.Player
		if x.ValidateLoaded() == nil || x.Player != v {
			t.Fatal("malformed town save accepted or silently moved", v)
		}
	}
	rejected(func(x *State) { x.TownVisit.Zone = "other" })
	rejected(func(x *State) { x.Version = 1 })
	rejected(func(x *State) { x.TownVisit = nil })
	rejected(func(x *State) { x.TownVisit.FarmReturn = At(40, 70).Center() })
	rejected(func(x *State) { x.Player = world.Vec{X: 5, Y: 99999} })
	rejected(func(x *State) { x.Player = At(15, 9).Center() }) // inside glasshouse wall
	if s.Player != origin {
		t.Fatal("bad fixture mutated baseline")
	}
}

func TestOldFarmWithBlockedTownArrivalIsNotRearranged(t *testing.T) {
	s := New()
	p := townCell(rivercontent.Active().Town.Portal.FarmArrival)
	s.Objects = append(s.Objects, Object{Kind: Barrel, Foot: p})
	s.mark(len(s.Objects) - 1)
	before := townRead(t, townBytes(t, s))
	gate := FarmTownGate()
	s.Player = gate.Center()
	if !s.TryTravel() || s.TownVisit.FarmReturn != gate.Center() {
		t.Fatal("unsafe old arrival not replaced by actual departure")
	}
	s.Player = TownExit().Center()
	if !s.TryTravel() || s.Player != gate.Center() || s.Index(p) < 0 {
		t.Fatal("blocked return moved a saved object")
	}
	before.Player = gate.Center()
	if !bytes.Equal(townBytes(t, before), townBytes(t, s)) {
		t.Fatal("grandfathered structure was changed")
	}
	if s.Place(Object{Kind: Fence, Foot: gate}, -1, true) != blockedTownGate {
		t.Fatal("future construction may cover marker")
	}
}

func TestTownGateBuildCannotSealApproachOrInvalidateLegacyFarm(t *testing.T) {
	s := New()
	g := FarmTownGate()
	s.Stock[Fence] += 32
	last := g.Add(-1, 0)
	for row := -1; row <= 1; row++ {
		for col := -2; col <= 2; col++ {
			if abs(row) != 1 && abs(col) != 2 {
				continue
			}
			p := g.Add(row, col)
			if p == last {
				continue
			}
			if why := s.Place(Object{Kind: Fence, Foot: p}, -1, true); why != "" {
				t.Fatalf("ring fixture failed: %v %s", p, why)
			}
		}
	}
	o := Object{Kind: Fence, Foot: last}
	before := townBytes(t, s)
	for _, commit := range []bool{false, true} {
		if why := s.Place(o, -1, commit); why != blockedTownGate || !bytes.Equal(before, townBytes(t, s)) {
			t.Fatalf("sealed travel or failed to restore preview %t: %s", commit, why)
		}
	}
	// A legitimate pre-town farm could already have built that last segment.
	// It must still validate, and an unrelated new fence may still be built.
	s.Objects = append(s.Objects, o)
	s.mark(len(s.Objects) - 1)
	if e := s.ValidateLoaded(); e != nil {
		t.Fatal(e)
	}
	if why := s.Place(Object{Kind: Fence, Foot: At(67, 96)}, -1, true); why != "" {
		t.Fatalf("unrelated build denied due to a legacy gate: %s", why)
	}
}

func TestTownReopenAfterVenueRemovedOrMoved(t *testing.T) {
	old := rivercontent.Active()
	t.Cleanup(func() {
		if e := UseContent(old); e != nil {
			t.Fatal(e)
		}
	})
	farm := New()
	enterVillage(t, farm)
	var oldApproach world.Vec
	for _, f := range old.Town.Fixtures {
		if f.ID == "seed-house" {
			oldApproach = townCell(*f.Approach).Center()
		}
	}
	farm.Player = oldApproach
	saved := townBytes(t, farm)
	pack, e := rivercontent.Bundled()
	if e != nil {
		t.Fatal(e)
	}
	// A town uses stable identities, not serialized indices. Retire an
	// unrelated decor ID and move a different decor's footing onto our feet.
	kept := pack.Town.Fixtures[:0]
	for _, f := range pack.Town.Fixtures {
		if f.ID == "greens-barrel" {
			continue
		}
		if f.ID == "west-bench" {
			f.Cell = [2]int{24, 12}
		}
		kept = append(kept, f)
	}
	pack.Town.Fixtures = kept
	selectPack := func() {
		t.Helper()
		dir := t.TempDir()
		for name, doc := range map[string]any{"objects.v1.json": pack.Objects, "trees.v1.json": pack.Trees, "terrain.v1.json": pack.Terrain, "town.v1.json": pack.Town} {
			b, e := json.Marshal(doc)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
				t.Fatal(e)
			}
		}
		r, e := rivercontent.LoadDir(dir)
		if e != nil {
			t.Fatal(e)
		}
		if e = UseContent(r); e != nil {
			t.Fatal(e)
		}
	}
	selectPack()
	s := townRead(t, saved)
	if s.Player != oldApproach || s.TownVisit.Content != currentTownContent() {
		t.Fatal("retired decor moved a valid standing player")
	}
	// Now place the west bench exactly on formerly open plaza (not a
	// service approach or portal). It is illegal to stand on its rectangle.
	q := At(23, 12)
	s.Player = q.Center()
	saved = townBytes(t, s)
	for i := range pack.Town.Fixtures {
		if pack.Town.Fixtures[i].ID == "west-bench" {
			pack.Town.Fixtures[i].Cell = [2]int{q.Row, q.Col}
		}
	}
	selectPack()
	x := townRead(t, saved)
	if x.Player != townCell(pack.Town.Portal.TownArrival).Center() || x.TownVisit.FarmReturn != s.TownVisit.FarmReturn || x.Coins != s.Coins || x.Minutes != s.Minutes {
		t.Fatal("moved-wall safe landing lost journey content")
	}
	bad := *s
	bad.Player.X = -5
	if bad.ValidateLoaded() == nil || bad.Player.X != -5 {
		t.Fatal("changed pack rescued out-of-bounds save")
	}
}
