package river

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func fillLivestock(s *State, i, n int) {
	for len(s.Objects[i].Herd) < n {
		s.NextAnimal++
		s.Objects[i].Herd = append(s.Objects[i].Herd, Animal{ID: s.NextAnimal})
	}
}
func TestLivestockLifeContinuityAndClearance(t *testing.T) {
	s, custom, gate := customPastureFixture(t)
	pens := []int{s.Index(At(65, 80)), s.Index(At(65, 105)), custom}
	for j, i := range pens {
		n := 4
		if j == 2 {
			n = 12
		}
		fillLivestock(s, i, n)
	}
	s.PreparePenLayouts()
	// Durable state is unchanged by a warm projection, even with many animals.
	before, _ := json.Marshal(s)
	for _, i := range pens {
		for j := range s.Objects[i].Herd {
			if _, ok := s.LivestockPoseAt(i, j, .75); !ok {
				t.Fatalf("missing %d/%d", i, j)
			}
		}
	}
	after, _ := json.Marshal(s)
	if !slices.Equal(before, after) {
		t.Fatal("pose mutated durable state")
	}
	for _, i := range pens {
		n := len(s.Objects[i].Herd)
		prev := make([]LivestockPose, n)
		walked := make([]bool, n)
		idle, forage, mixed := false, false, false
		w := weatherCursor{phase: 0, remaining: 30, seed: 123456}
		lastMinute := 350
		// 10k contiguous time samples across dawn, night, rain transitions.
		for sample := 0; sample < 10000; sample++ {
			sec := float64(350*2) + float64(sample)*.2
			s.Minutes = int(sec / 2)
			for lastMinute < s.Minutes {
				w.advance()
				lastMinute++
			}
			s.Phase, s.Remaining, s.Seed = w.phase, w.remaining, w.seed
			f := sec/2 - float64(s.Minutes)
			var points [12]world.Vec
			moving := 0
			for j := range n {
				p, ok := s.LivestockPoseAt(i, j, f)
				if !ok || !s.livestockSweep(s.Objects[i].Kind, p.Position, p.Position) {
					t.Fatalf("unsafe pose i%d j%d sample%d %+v", i, j, sample, p)
				}
				for _, q := range points[:j] {
					if world.Dist2(q, p.Position) < 32*32-1e-6 {
						t.Fatalf("overlap %v %v", q, p.Position)
					}
				}
				points[j] = p.Position
				if sample > 0 && math.Sqrt(world.Dist2(prev[j].Position, p.Position)) > 4.8 {
					t.Fatalf("teleport %d/%d: %v -> %v", i, j, prev[j], p)
				}
				if p.Action == LivestockWalk {
					moving++
					walked[j] = true
					if p.Distance < 0 || p.Distance > 16 || p.Elapsed < 0 {
						t.Fatal("bad walk metrics", p)
					}
				}
				idle = idle || p.Action == LivestockIdle
				forage = forage || p.Action == LivestockForage
				prev[j] = p
			}
			mixed = mixed || moving > 0 && moving < n
		}
		if !idle || !forage || !mixed {
			t.Fatal("missing activity variation", i, idle, forage, mixed)
		}
		count := 0
		for _, m := range walked {
			if m {
				count++
			}
		}
		if count < n/2 {
			t.Fatal("too few safe moving animals", count, n)
		}
		if a := testing.AllocsPerRun(1000, func() { s.LivestockPoseAt(i, 0, .5) }); a != 0 {
			t.Fatal("allocated while projecting pose", a)
		}
	}
	// Closed versus open gate is not an excuse to leave the enclosed region.
	if !s.Remove(s.Index(gate)) {
		t.Fatal("gate removal")
	}
	s.PreparePenLayouts()
	if _, ok := s.LivestockPoseAt(s.Index(At(76, 122)), 0, 0); ok {
		t.Fatal("open pasture drew animal outside")
	}
}

// Fully legal Standard placements on a disposable synthetic farm. Herd size
// follows the existing four-stock cap; the setup is not a playthrough.
func TestLivestockLifeDenseAndReload(t *testing.T) {
	s := New()
	s.surfaceNodesEnabled = false
	for i := len(s.Objects) - 1; i >= 0; i-- {
		if !s.Objects[i].Kind.Interactive() {
			s.detachObject(i)
		}
	}
	var indices []int
	for i, o := range s.Objects {
		if o.Kind.Pen() {
			fillLivestock(s, i, 4)
			indices = append(indices, i)
		}
	}
	s.Stock[Coop] = 100
	s.Stock[Barn] = 100
	for row := 12; row < Rows-2 && len(indices) < 75; row += 10 {
		for col := 6; col < Cols-5 && len(indices) < 75; col += 10 {
			k := Coop
			if len(indices)%2 == 0 {
				k = Barn
			}
			p := At(row, col)
			if s.Place(Object{Kind: k, Foot: p}, -1, true) != "" {
				continue
			}
			i := s.Index(p)
			fillLivestock(s, i, 4)
			indices = append(indices, i)
		}
	}
	if len(indices) != 75 {
		t.Fatalf("only %d valid pens", len(indices))
	}
	s.PreparePenLayouts()
	for _, count := range []int{18, 36, 75} {
		for sample := 0; sample < 120; sample++ {
			for _, i := range indices[:count] {
				for j := range 4 {
					p, ok := s.LivestockPoseAt(i, j, float64(sample)/120)
					if !ok || !s.livestockSweep(s.Objects[i].Kind, p.Position, p.Position) {
						t.Fatalf("unsafe dense pose count=%d i%d j%d", count*4, i, j)
					}
				}
			}
		}
		alloc := testing.AllocsPerRun(10, func() {
			for _, i := range indices[:count] {
				for j := range 4 {
					s.LivestockPoseAt(i, j, .5)
				}
			}
		})
		if alloc != 0 {
			t.Fatalf("%d animals allocated %g", count*4, alloc)
		}
	}
	// Reopen exact same saved minute; cached layout derives deterministically.
	s.Minutes = 1105
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var restored State
	if err = json.Unmarshal(b, &restored); err != nil {
		t.Fatal(err)
	}
	if err = restored.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	restored.PreparePenLayouts()
	for _, i := range indices {
		j := restored.Index(s.Objects[i].Foot)
		for slot := range 4 {
			a, ok := s.LivestockPoseAt(i, slot, 0)
			b, ok2 := restored.LivestockPoseAt(j, slot, 0)
			if !ok || !ok2 || a != b {
				t.Fatalf("reload pose changed %+v %+v", a, b)
			}
		}
	}
}

func BenchmarkLivestockPose300(b *testing.B) {
	s := New()
	// Reuse the warmed Standard projection for 300 pose evaluations, each
	// unique slot/identity in its own call. Dense legal geometry is separately
	// covered by TestLivestockLifeDenseAndReload.
	i := s.Index(At(65, 105))
	fillLivestock(s, i, 4)
	s.PreparePenLayouts()
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		for j := 0; j < 300; j++ {
			s.LivestockPoseAt(i, j%4, float64(n%120)/120)
		}
	}
}

func TestLivestockLifeRestEpisodeForecast(t *testing.T) {
	s := New()
	i := s.Index(At(65, 105))
	fillLivestock(s, i, 4)
	s.PreparePenLayouts()
	// Sustained rain in midday, then dry night: no new walking, no
	// stationary drift, exact home within every fixed episode.
	for _, fixture := range []struct{ minute, phase int }{{720, 3}, {1250, 0}} {
		s.Minutes, s.Phase, s.Remaining = fixture.minute, fixture.phase, 600
		var previous [4]LivestockPose
		for sample := 0; sample < 1200; sample++ {
			s.Minutes = fixture.minute + sample/120
			s.Remaining = 600 - sample/120
			for j := range 4 {
				p, ok := s.LivestockPoseAt(i, j, float64(sample%120)/120)
				if !ok || p.Action != LivestockIdle || p.Distance != 0 {
					t.Fatalf("rest started walking: %+v", p)
				}
				if sample > 0 && p.Position != previous[j].Position {
					t.Fatal("idle sliding", p, previous[j])
				}
				previous[j] = p
			}
		}
	}
	// Use a real forecast through the rain ramp and phase changes, not
	// discontinuously replacing the weather. Endpoint decision remains
	// stable even when a phase changes before an episode boundary.
	for _, start := range []struct{ minute, phase, remaining int }{{355, 2, 15}, {1135, 0, 300}, {720, 3, 8}} {
		w := weatherCursor{phase: start.phase, remaining: start.remaining, seed: 123456}
		var previous [4]LivestockPose
		minute := start.minute
		for sample := 0; sample < 2400; sample++ {
			now := start.minute + sample/120
			for minute < now {
				w.advance()
				minute++
			}
			s.Minutes, s.Phase, s.Remaining, s.Seed = minute, w.phase, w.remaining, w.seed
			for j := range 4 {
				p, ok := s.LivestockPoseAt(i, j, float64(sample%120)/120)
				if !ok {
					t.Fatal("lost animal")
				}
				if sample > 0 && math.Sqrt(world.Dist2(previous[j].Position, p.Position)) > .381 {
					t.Fatalf("seam jump %v -> %v", previous[j], p)
				}
				previous[j] = p
			}
		}
	}
}

// Presentation queries do not allocate globally unique transaction identity.
// Keep exact deterministic QA state, durable save bytes, and old transaction
// session invalidation independent of warmed renderer projections.
func TestLivestockLifeCacheDoesNotAllocateTransactionSession(t *testing.T) {
	a, b := New(), New()
	for _, s := range []*State{a, b} {
		i := s.Index(At(65, 105))
		before, _ := json.Marshal(s)
		s.PreparePenLayouts()
		if _, ok := s.LivestockPoseAt(i, 0, .5); !ok {
			t.Fatal("missing warmed pose")
		}
		if s.penLayout.session != 0 {
			t.Fatal("read-only livestock assigned transaction identity")
		}
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		after, _ := json.Marshal(s)
		if !slices.Equal(before, after) {
			t.Fatal("validation/projection mutated durable fields")
		}
		if s.penLayout.statuses != nil || s.penLayout.roams != nil || s.penLayout.livestock != nil || s.penLayout.standardLivestock != nil {
			t.Fatal("validation left derived projections")
		}
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("independent warmed/validated worlds differ")
	}
	ia, ib := a.Index(At(65, 105)), b.Index(At(65, 105))
	ra, ok := a.PenRefAt(ia)
	rb, ok2 := b.PenRefAt(ib)
	if !ok || !ok2 || ra.session == 0 || rb.session == 0 || ra.session == rb.session {
		t.Fatal("real transaction refs lack unique identity")
	}
	if _, ok := a.ResolvePenRef(rb); ok {
		t.Fatal("foreign ref accepted")
	}
	a.PreparePenLayouts()
	if _, ok := a.ResolvePenRef(ra); !ok {
		t.Fatal("warm projection invalidated valid ref")
	}
	a.InvalidatePenLayout()
	if _, ok := a.ResolvePenRef(ra); ok {
		t.Fatal("layout-invalid ref revived")
	}
	ref, _ := a.PenRefAt(ia)
	if err := a.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.ResolvePenRef(ref); ok {
		t.Fatal("reload revived old session ref")
	}
}
