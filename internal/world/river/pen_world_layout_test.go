package river

import (
	rivercontent "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	"cozyfarm.local/golang/internal/world/river/pasture"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func cleanPastureFixture(t testing.TB) *State {
	t.Helper()
	s := New()
	s.surfaceNodesEnabled = false // synthetic QA region; no resource respawn in fixture
	for i := len(s.Objects) - 1; i >= 0; i-- {
		o := s.Objects[i]
		if !o.Kind.Interactive() && o.Foot.Row >= 69 && o.Foot.Row <= 93 && o.Foot.Col >= 108 && o.Foot.Col <= 136 {
			s.detachObject(i)
		}
	}
	return s
}
func customPastureFixture(t testing.TB) (*State, int, Cell) {
	t.Helper()
	s := cleanPastureFixture(t)
	// Compact barn at H; three-sided work followed by gate, then final fence.
	foot := At(76, 122)
	s.Stock[Barn] = 1
	s.Stock[Fence] = 100
	s.Stock[Gate] = 10
	if e := s.Place(Object{Kind: Barn, Foot: foot, Pen: &PenMeta{ID: 1, Schema: PenMetaSchema, Mode: PenCustom, Level: 1}}, -1, true); e != "" {
		t.Fatal("custom placement", e)
	}
	// Isolated geometry test explicitly unlocks the final tier; L2 owns purchase.
	s.Objects[s.Index(foot)].Pen.Level = 3
	s.InvalidatePenLayout()
	gate := At(87, 122)
	if e := s.Place(Object{Kind: Gate, Foot: gate}, -1, true); e != "" {
		t.Fatal("gate placement", e)
	}
	for r := 72; r <= 87; r++ {
		for c := 112; c <= 132; c++ {
			p := At(r, c)
			if (r == 72 || r == 87 || c == 112 || c == 132) && p != gate {
				if e := s.Place(Object{Kind: Fence, Foot: p}, -1, true); e != "" {
					t.Fatalf("fence %v: %s", p, e)
				}
			}
		}
	}
	return s, s.Index(foot), gate
}
func TestCustomPenGeometryAndLiveCapacityQA(t *testing.T) {
	s, i, gate := customPastureFixture(t)
	o := s.Objects[i]
	if w := o.FootprintSpec(); w.Width != 7 || w.Depth != 2 {
		t.Fatal(w)
	}
	if PenRailPresent(o, o.Foot) {
		t.Fatal("custom integrated rail still rendered")
	}
	before, _ := json.Marshal(s)
	status, ok := s.PenStatusAt(i)
	if !ok || status.Reason != PenReady || status.Capacity != 12 || status.LevelCapacity != 12 || status.UsableTiles < 72 {
		t.Fatalf("bad custom layout reason=%v cap=%d usable=%d gates=%v", status.Reason, status.Capacity, status.UsableTiles, status.Gates)
	}
	after, _ := json.Marshal(s)
	if !slices.Equal(before, after) {
		t.Fatal("preview changed durable data")
	}
	ref := status.Ref
	// Copy the projection; attempting to mutate it cannot poison cached area.
	if len(status.Usable) > 0 {
		status.Usable[0] = Cell{999, 999}
	}
	status2, _ := s.PenStatusAt(i)
	if status2.Usable[0] == (Cell{999, 999}) {
		t.Fatal("cached projection aliased")
	}
	for j := 0; j < 12; j++ {
		s.NextAnimal++
		s.Objects[i].Herd = append(s.Objects[i].Herd, Animal{ID: s.NextAnimal})
	}
	for j := 0; j < 12; j++ {
		if v, ok := s.PenAnimalPose(i, j, 0.3); !ok || !Locate(v).Valid() {
			t.Fatalf("unsafe pose %d %v %v", j, v, ok)
		}
	}
	// Remove a harmless rail next to gate-free side; animals stay in herd,
	// capacity becomes zero, and stale ref cannot authorize a purchase.
	gap := At(72, 118)
	if !s.Remove(s.Index(gap)) {
		t.Fatal("could not remove rail")
	}
	i = s.Index(o.Foot)
	status, _ = s.PenStatusAt(i)
	if status.Reason != PenOpenBoundary || status.Capacity != 0 || status.HerdCount != 12 {
		t.Fatalf("broken pasture %+v", status)
	}
	if _, ok = s.ResolvePenRef(ref); ok {
		t.Fatal("stale layout ref resolved")
	}
	if _, ok = s.PenAnimalPose(i, 0, 0); ok {
		t.Fatal("animal drawn outside closed region")
	}
	if e := s.Place(Object{Kind: Fence, Foot: gap}, -1, true); e != "" {
		t.Fatal(e)
	}
	status, _ = s.PenStatusAt(s.Index(o.Foot))
	if status.Capacity != 12 || status.HerdCount != 12 {
		t.Fatalf("repair %+v", status)
	}
	if s.Index(gate) < 0 {
		t.Fatal("gate unexpectedly removed")
	}
}
func TestStandardPenMetadataCeilingQA(t *testing.T) {
	s := New()
	i := s.Index(At(65, 80))
	status, ok := s.PenStatusAt(i)
	if !ok || status.Mode != PenStandard || status.Capacity != 4 || status.Ref.ID != 0 {
		t.Fatalf("legacy %+v", status)
	}
	ref := status.Ref
	if idx, ok := s.ResolvePenRef(ref); !ok || idx != i {
		t.Fatal("legacy reference not valid")
	}
	other := *s
	if _, ok := other.ResolvePenRef(ref); ok {
		t.Fatal("old session ref accepted")
	}
	s.Objects[i].Pen = &PenMeta{ID: 1, Schema: 1, Mode: PenStandard, Level: 2}
	s.NextPenID = 1
	if err := s.Validate(); err == nil {
		t.Fatal("Standard accepted wrong durable level")
	}
}
func BenchmarkCustomPenCachedStatusQA(b *testing.B) {
	s, i, _ := customPastureFixture(b)
	_, _ = s.PenStatusAt(i)
	b.ResetTimer()
	b.ReportAllocs()
	for j := 0; j < b.N; j++ {
		if v, ok := s.PenStatusAt(i); !ok || v.Capacity != 12 {
			b.Fatal(v.Capacity)
		}
	}
}
func BenchmarkCustomPenAdapterColdQA(b *testing.B) {
	s, i, _ := customPastureFixture(b)
	b.ResetTimer()
	b.ReportAllocs()
	for j := 0; j < b.N; j++ {
		s.InvalidatePenLayout()
		if v, ok := s.PenStatusAt(i); !ok || v.Capacity != 12 {
			b.Fatal(v.Capacity)
		}
	}
}

func TestCustomPenFieldTopologyAndSafeMixedMotion(t *testing.T) {
	s, i, _ := customPastureFixture(t)
	v, _ := s.PenStatusAt(i)
	var tile Cell
	for _, p := range v.Usable {
		if s.CanCultivate(p) {
			tile = p
			break
		}
	}
	if tile == (Cell{}) {
		t.Fatal("no usable cultivable tile")
	}
	if n := s.Use(Hoe, tile, At(1, 0), 0); n != 1 {
		t.Fatal("hoe failed")
	}
	changed, _ := s.PenStatusAt(i)
	if slices.Contains(changed.Usable, tile) {
		t.Fatal("tilled land still counted")
	}
	if _, ok := s.ResolvePenRef(v.Ref); ok {
		t.Fatal("field changed but ref still valid")
	}
	if n := s.Use(Clear, tile, At(1, 0), 0); n != 1 {
		t.Fatal("clear failed")
	}
	restored, _ := s.PenStatusAt(i)
	if restored.Capacity != 12 || !slices.Contains(restored.Usable, tile) {
		t.Fatal("cleared tile did not invalidate cache")
	}
	for j := 0; j < 12; j++ {
		s.NextAnimal++
		s.Objects[i].Herd = append(s.Objects[i].Herd, Animal{ID: s.NextAnimal})
	}
	for minute := 360; minute < 1320; minute += 37 {
		s.Minutes = minute
		var positions []world.Vec
		for j := 0; j < 12; j++ {
			p, ok := s.PenAnimalPose(i, j, float64(j%5)/5)
			if !ok {
				t.Fatalf("missing safe pose at %d slot %d", minute, j)
			}
			for _, other := range positions {
				if world.Dist2(p, other) < 32*32-0.0001 {
					t.Fatalf("animal paths collide at %d", minute)
				}
			}
			positions = append(positions, p)
		}
	}
}

func BenchmarkTwelveCustomPenAdaptersQA(b *testing.B) {
	s := New()
	s.surfaceNodesEnabled = false
	// Synthetic dense world just for recomputation benchmarking; source
	// save is never touched. Keep legacy buildings outside this block.
	for i := len(s.Objects) - 1; i >= 0; i-- {
		o := s.Objects[i]
		if !o.Kind.Interactive() && o.Foot.Row <= 52 && o.Foot.Col <= 87 {
			s.detachObject(i)
		}
	}
	var indices []int
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			top, left := 4+y*16, 4+x*20
			s.NextPenID++
			i := len(s.Objects)
			indices = append(indices, i)
			s.Objects = append(s.Objects, Object{Kind: Coop, Foot: At(top+4, left+7), Pen: &PenMeta{ID: s.NextPenID, Schema: PenMetaSchema, Mode: PenCustom, Level: 3}})
			s.mark(i)
			for row := top; row <= top+12; row++ {
				for col := left; col <= left+14; col++ {
					if row != top && row != top+12 && col != left && col != left+14 {
						continue
					}
					p := At(row, col)
					k := Fence
					if row == top+12 && col == left+7 {
						k = Gate
					}
					j := len(s.Objects)
					s.Objects = append(s.Objects, Object{Kind: k, Foot: p})
					s.mark(j)
				}
			}
		}
	}
	b.ResetTimer()
	b.ReportAllocs()
	for j := 0; j < b.N; j++ {
		s.InvalidatePenLayout()
		for _, i := range indices {
			if v, ok := s.PenStatusAt(i); !ok || v.Capacity != 12 {
				b.Fatalf("pen %d capacity %d reason %d", i, v.Capacity, v.Reason)
			}
		}
	}
}

func TestPreparePenLayoutsKeepsWarmRevision(t *testing.T) {
	s, i, _ := customPastureFixture(t)
	s.PreparePenLayouts()
	ref, _ := s.PenRefAt(i)
	for j := 0; j < 120; j++ {
		s.PreparePenLayouts()
		if _, ok := s.ResolvePenRef(ref); !ok {
			t.Fatal("warm cache bumped layout revision")
		}
		if st, ok := s.PenStatusAt(i); !ok || st.Capacity != 12 {
			t.Fatal("unexpected warm layout")
		}
	}
}

func TestForeignCustomFootprintWithBlockedSeedQA(t *testing.T) {
	s, i, gate := customPastureFixture(t)
	// A neighboring house can have a blocked seed on a gate boundary;
	// shared-seed topology alone must not let the first house count it.
	o := Object{Kind: Coop, Foot: gate.Add(-1, 0), Pen: &PenMeta{ID: 2, Schema: 1, Mode: PenCustom, Level: 1}}
	for p := range o.Cells {
		if s.Index(p) >= 0 || Land(p) >= Water {
			t.Fatalf("bad test footprint %v", p)
		}
	}
	j := len(s.Objects)
	s.Objects = append(s.Objects, o)
	s.mark(j)
	s.NextPenID = 2
	s.structureEpoch++
	if v, _ := s.PenStatusAt(i); v.Reason != PenSharedRegion || v.Capacity != 0 {
		t.Fatalf("other footprint accepted: reason=%v cap=%d", v.Reason, v.Capacity)
	}
	if v, _ := s.PenStatusAt(j); v.Reason != PenSeedBlocked || v.Capacity != 0 {
		t.Fatalf("blocked other seed accepted: reason=%v cap=%d", v.Reason, v.Capacity)
	}
}

func TestLegacyContactOutsideCustomAndSamePointerReloadRef(t *testing.T) {
	s, i, _ := customPastureFixture(t)
	ref, _ := s.PenRefAt(i)
	penID := s.NextPenID
	p := At(67, 96)
	s.Stock[Gate]++
	if why := s.Place(Object{Kind: Gate, Foot: p}, -1, true); why != "" {
		t.Fatal(why)
	}
	ref, _ = s.PenRefAt(i)
	near := p.Center().Add(world.Vec{X: 6, Y: 3})
	s.Player = near
	if s.Fits(near) || !s.legacyPositionWasFree() {
		t.Fatal("legacy fixture lost its historical witness")
	}
	if err := s.ValidateLoaded(); err != nil || s.Player == near || !s.Fits(s.Player) {
		t.Fatalf("unrelated legacy contact lost: %v %v", s.Player, err)
	}
	if _, ok := s.ResolvePenRef(ref); ok {
		t.Fatal("same pointer reload retained old quote")
	}
	if s.NextPenID != penID {
		t.Fatal("reload allocated an ID")
	}
	s.Player = s.Objects[i].Foot.Center()
	bad := s.Player
	if !s.customPenContactCollision(bad) || s.ValidateLoaded() == nil || s.Player != bad {
		t.Fatal("invalid contact inside new Custom house auto-recovered")
	}
}

func TestPenServiceLaneRealSweepAndTroughCells(t *testing.T) {
	s, i, _ := customPastureFixture(t)
	v, _ := s.PenStatusAt(i)
	if !v.HasTrough || len(v.TroughCells) != 2 || len(v.ServiceLane) == 0 || v.ServiceLane[len(v.ServiceLane)-1] != v.ShelterSeed {
		t.Fatalf("missing domain prop/lane layout")
	}
	a, b := v.TroughCells[0], v.TroughCells[1]
	if b != a.Add(0, 1) || v.TroughAnchor.X != float64(b.Col*16) || v.TroughAnchor.Y != float64(a.Row*16+14) {
		t.Fatal("incorrect trough anchor")
	}
	for _, p := range v.TroughCells {
		if slices.Contains(v.Usable, p) || slices.Contains(v.ServiceLane, p) || slices.Contains(v.Anchors, p) {
			t.Fatal("trough footprint reused")
		}
	}
	for k := 1; k < len(v.ServiceLane); k++ {
		if !s.routeEdge(v.ServiceLane[k-1].Center(), v.ServiceLane[k].Center()) {
			t.Fatal("lane not genuinely traversable")
		}
	}
	// Safe player/animal traversability can differ with authored feet.
	// Use a real, validated temporary content pack with a taller player
	// sole, then find a concrete collision edge that a chicken can cross.
	old := rivercontent.Active()
	bundle, err := rivercontent.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	bundle.Terrain.PlayerSole = rivercontent.SoleSpec{Left: -3, Right: 3, Top: -6, Bottom: 0}
	// Test-only content raises the north hinge clearance to match the taller sole.
	bundle.Objects.Gate.North.Box[3] = -6
	dir := t.TempDir()
	for name, doc := range map[string]any{"objects.v1.json": bundle.Objects, "terrain.v1.json": bundle.Terrain, "trees.v1.json": bundle.Trees} {
		data, e := json.Marshal(doc)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, name), data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	reg, e := rivercontent.LoadDir(dir)
	if e != nil {
		t.Fatal("valid wider sole fixture", e)
	}
	if e = UseContent(reg); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := UseContent(old); e != nil {
			t.Error(e)
		}
	})
	qa := cleanPastureFixture(t)
	p, q := At(76, 120), At(76, 121)
	qa.Stock[Lamp]++
	// Offset lamp in the neighboring row protrudes into the top of
	// the taller player sole only, midway between free endpoints.
	if why := qa.Place(Object{Kind: Lamp, Foot: p.Add(-1, 0), SubCol: 2, SubRow: 1}, -1, true); why != "" {
		t.Fatal(why)
	}
	if !qa.Fits(p.Center()) || !qa.Fits(q.Center()) || !qa.penAnimalSweep(Coop, p, q) || qa.routeEdge(p.Center(), q.Center()) {
		t.Fatalf("bad real chicken/player sweep fixture: endpoints=%v/%v animal=%v player=%v", qa.Fits(p.Center()), qa.Fits(q.Center()), qa.penAnimalSweep(Coop, p, q), qa.routeEdge(p.Center(), q.Center()))
	}
	m := make([]pasture.Reach, Size)
	m[p.ID()] = pasture.Reach{Safe: true, Anchor: true, Edges: pasture.East}
	m[q.ID()] = pasture.Reach{Safe: true, Anchor: true, Edges: pasture.West}
	if lane := qa.penServiceLane(pasture.Region{Gates: []int{1}}, p.ID(), m, map[int][2]Cell{1: {q, Cell{}}}); len(lane) != 0 {
		t.Fatal("animal-only edge accepted as player service lane")
	}
}

func TestCustomRoofProjectionExcludesRoamButNotPlayerCollision(t *testing.T) {
	s, i, _ := customPastureFixture(t)
	o := s.Objects[i]
	occ := penVisualOccluders(s.Objects)
	behind := o.Foot.Add(-3, 0).Center()
	if !s.Fits(behind) || penAnimalVisible(Barn, behind, behind, occ) {
		t.Fatal("fixture must be walkable to player but obscured to animal")
	}
	status, _ := s.PenStatusAt(i)
	if status.Capacity != 12 {
		t.Fatalf("visible yard capacity %d", status.Capacity)
	}
	for j := 0; j < 12; j++ {
		s.NextAnimal++
		s.Objects[i].Herd = append(s.Objects[i].Herd, Animal{ID: s.NextAnimal})
	}
	for minute := 360; minute < 1200; minute += 7 {
		s.Minutes = minute
		for j := 0; j < 12; j++ {
			v, ok := s.PenAnimalPose(i, j, .37)
			if !ok || !penAnimalVisible(Barn, v, v, occ) {
				t.Fatalf("obscured animal %d at minute %d: %v", j, minute, v)
			}
		}
	}
	for _, path := range s.penLayout.roams[i] {
		if !penAnimalVisible(Barn, From(path.Start).Center(), From(path.End).Center(), occ) {
			t.Fatal("swept segment enters projected roof")
		}
	}
	// Geometry from verified registry source and the H+8 draw registration.
	found := false
	for _, h := range occ {
		if h.bounds.Dx() == 102 && h.bounds.Dy() == 116 && h.bounds.Max.Y == int(o.Anchor().Y)+8 {
			found = true
		}
	}
	if !found {
		t.Fatal("custom barn projection does not match verified source")
	}
}

func TestPenRenderStatusNarrowSnapshot(t *testing.T) {
	s, i, _ := customPastureFixture(t)
	s.PreparePenLayouts()
	full, _ := s.PenStatusAt(i)
	narrow, ok := s.PenRenderStatusAt(i)
	if !ok || narrow.Ref != full.Ref || narrow.Mode != full.Mode || narrow.Reason != full.Reason || narrow.TroughAnchor != full.TroughAnchor || narrow.HasTrough != full.HasTrough || !slices.Equal(narrow.ServiceLane, full.ServiceLane) || !slices.Equal(narrow.TroughCells, full.TroughCells) {
		t.Fatal("render projection differs from authoritative status")
	}
	narrow.ServiceLane[0] = Cell{999, 999}
	narrow.TroughCells[0] = Cell{999, 999}
	recheck, _ := s.PenRenderStatusAt(i)
	if !slices.Equal(recheck.ServiceLane, full.ServiceLane) || !slices.Equal(recheck.TroughCells, full.TroughCells) {
		t.Fatal("render projection aliases cached state")
	}
	std, ok := s.PenRenderStatusAt(s.Index(At(65, 80)))
	if !ok || std.Mode != PenStandard || std.Reason != PenReady || std.HasTrough || len(std.ServiceLane) != 0 {
		t.Fatal("standard render contract changed")
	}
}

func BenchmarkPenRenderStatusWarmQA(b *testing.B) {
	s, i, _ := customPastureFixture(b)
	s.PreparePenLayouts()
	b.ResetTimer()
	b.ReportAllocs()
	for j := 0; j < b.N; j++ {
		if v, ok := s.PenRenderStatusAt(i); !ok || !v.HasTrough {
			b.Fatal("missing render view")
		}
	}
}
