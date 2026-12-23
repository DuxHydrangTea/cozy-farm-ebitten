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
	walkTownTo(t, reopened, TownExit())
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
		a := townCell(f.Cell).Center()
		boxes := [][4]int{f.Solid}
		for _, profile := range td.Art {
			if profile.ID == f.Sprite {
				boxes = profile.Solids
				break
			}
		}
		// A multi-wing building can have a genuine open passage on its
		// centerline. Assert a stopped sweep only when real walls cross it.
		front := townCell(*f.Approach).Center()
		top, cross := 0, false
		for _, b := range boxes {
			if b[0] >= b[2] || b[1] >= b[3] {
				continue
			}
			top = min(top, b[1])
			if front.X+float64(currentSole().Right) >= a.X+float64(b[0]) && front.X+float64(currentSole().Left) < a.X+float64(b[2]) && front.Y >= a.Y+float64(b[3]) {
				cross = true
			}
		}
		back := world.Vec{X: front.X, Y: a.Y + float64(top) - 3}
		s.Player = back
		if s.NearbyVenue() == f.ID {
			t.Fatalf("%s accepted interaction behind its wall", f.ID)
		}
		if cross && s.Fits(back) {
			s.Move(0, front.Y-back.Y)
			if s.Player != back {
				t.Fatal("tunnelled through registered facade", f.ID)
			}
		}

	}
	for _, n := range td.Residents {
		s.Player = townCell(n.Cell).Center()
		if !s.Fits(s.Player) || n.Venue != "" && (s.NearbyResident() != n.ID || s.NearbyVenue() != n.Venue) {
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
	rejected(func(x *State) {
		// A real blocked point, even if a future counter moves or uses several boxes.
		TownCollisionRects(func(b image.Rectangle) bool {
			x.Player = world.Vec{X: float64(b.Min.X+b.Max.X) / 2, Y: float64(b.Min.Y+b.Max.Y) / 2}
			return false
		})
	})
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
	// Turn a vacant non-venue cell into a temporary prop, then retire that
	// ID. Independent of the size, positions or names of permanent decor.
	q := townTestOpenCourt(t)
	probe := rivercontent.TownFixture{ID: "test-barrel", Name: "Test barrel", Sprite: "barrel", Cell: [2]int{q.Row - 1, q.Col}, Solid: [4]int{-6, -6, 6, 6}, Service: "none"}
	pack.Town.Fixtures = append(pack.Town.Fixtures, probe)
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
	saved = townBytes(t, s)
	pack.Town.Fixtures = pack.Town.Fixtures[:len(pack.Town.Fixtures)-1]
	selectPack()
	s = townRead(t, saved)
	if s.Player != oldApproach || s.TownVisit.Content != currentTownContent() {
		t.Fatal("retired decor moved a valid standing player")
	}
	// Move a solid onto formerly legal ground, away from any approach.
	s.Player = q.Center()
	saved = townBytes(t, s)
	probe.Cell = [2]int{q.Row, q.Col}
	pack.Town.Fixtures = append(pack.Town.Fixtures, probe)
	selectPack()
	x := townRead(t, saved)
	if x.Player != townCell(pack.Town.Portal.TownArrival).Center() || x.TownVisit.FarmReturn != s.TownVisit.FarmReturn || x.Coins != s.Coins || x.Minutes != s.Minutes {
		t.Fatal("moved-wall safe landing lost journey content")
	}
	// A changed pack may also surround, rather than occupy, old ground.
	pack.Town.Fixtures = pack.Town.Fixtures[:len(pack.Town.Fixtures)-1]
	for i, d := range [...]Cell{{0, -1}, {0, 1}, {-1, 0}, {1, 0}} {
		obj := probe
		obj.ID = []string{"ring-w", "ring-e", "ring-n", "ring-s"}[i]
		obj.Solid = [4]int{-8, -8, 8, 8}
		obj.Cell = [2]int{q.Row + d.Row, q.Col + d.Col}
		pack.Town.Fixtures = append(pack.Town.Fixtures, obj)
	}
	selectPack()
	if !townSweep(q.Center(), q.Center()) || townCanReturn(q.Center()) {
		t.Fatal("old feet should be clear but enclosed")
	}
	if v := townRead(t, saved); v.Player != townCell(pack.Town.Portal.TownArrival).Center() || v.Coins != s.Coins || v.TownVisit.FarmReturn != s.TownVisit.FarmReturn {
		t.Fatal("stranded valid feet not recovered")
	}
	// An invalid new save with the CURRENT digest is not a prior visit.
	same := *s
	stamp := *s.TownVisit
	stamp.Content = currentTownContent()
	same.TownVisit = &stamp
	if same.ValidateLoaded() == nil || same.Player != q.Center() {
		t.Fatal("same-digest enclosed feet were silently rescued")
	}
	malformed := *s
	stamp2 := *s.TownVisit
	stamp2.Content = "invalid"
	malformed.TownVisit = &stamp2
	if malformed.ValidateLoaded() == nil || malformed.Player != q.Center() {
		t.Fatal("malformed digest was treated as an older visit")
	}
	bad := *s
	bad.Player.X = -5
	if bad.ValidateLoaded() == nil || bad.Player.X != -5 {
		t.Fatal("changed pack rescued out-of-bounds save")
	}
}

func townTestOpenCourt(t *testing.T) Cell {
	t.Helper()
	td := &rivercontent.Active().Town
	for row := 3; row < td.Rows-3; row++ {
	outer:
		for col := 3; col < td.Cols-3; col++ {
			p := At(row, col)
			near := func(a [2]int) bool { return abs(row-a[0]) <= 3 && abs(col-a[1]) <= 3 }
			for _, f := range td.Fixtures {
				if near(f.Cell) || f.Approach != nil && near(*f.Approach) {
					continue outer
				}
			}
			for _, n := range td.Residents {
				if near(n.Cell) {
					continue outer
				}
			}
			if near(td.Portal.TownCell) || near(td.Portal.TownArrival) {
				continue
			}
			a, b := p.Add(-2, -2).Center(), p.Add(2, 2).Center()
			if townSweep(a, b) && townCanReturn(p.Center()) {
				return p
			}
		}
	}
	t.Fatal("no unoccupied generic fixture court in the selected town")
	return Cell{}
}
