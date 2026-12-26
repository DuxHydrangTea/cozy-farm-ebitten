package river

import (
	"cozyfarm.local/golang/internal/world"
	"encoding/json"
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
