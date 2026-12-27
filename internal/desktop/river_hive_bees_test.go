package desktop

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func hiveBeeFixture(n, count int) (*r.State, []riverHiveBeeSource) {
	s := r.New()
	s.Fields = map[int]r.Plot{}
	h := make([]riverHiveBeeSource, n)
	for i := range h {
		a := r.At(25+i/8*2, 30+i%8*3).Center()
		h[i] = riverHiveBeeSource{id: uint64(i + 1), anchor: a, door: a, count: count}
	}
	return s, h
}
func hiveBeePoses(b *riverHiveBees, s *r.State, reduced, export bool) []riverHiveBeePose {
	var p []riverHiveBeePose
	b.visit(s, 0, 0, r.Cols*r.Tile, r.Rows*r.Tile, reduced, export, func(v riverHiveBeePose) { p = append(p, v) })
	return p
}

func TestRiverHiveBeesCountCullAndReduced(t *testing.T) {
	for _, n := range []int{0, 1, 20, 100} {
		s, h := hiveBeeFixture(n, 7)
		var b riverHiveBees
		b.update(s, 0, h, false)
		if b.n != min(n*7, riverHiveBeeCap) {
			t.Fatal("cap/count", n, b.n)
		}
		if len(hiveBeePoses(&b, s, false, false)) != b.n || len(hiveBeePoses(&b, s, false, true)) != 0 {
			t.Fatal("export/count")
		}
		b.update(s, 1, h, true)
		a := hiveBeePoses(&b, s, true, false)
		b.update(s, 120, h, true)
		if !slices.Equal(a, hiveBeePoses(&b, s, true, false)) {
			t.Fatal("reduced motion moved")
		}
		for _, p := range a {
			if p.frame != 0 || p.row != 0 {
				t.Fatal("reduced animation")
			}
		}
		if len(a) == 0 {
			continue
		}
		p := a[0]
		seen := false
		b.visit(s, int(p.x)+16, int(p.y), 1, 1, true, false, func(v riverHiveBeePose) { seen = seen || v == p })
		if !seen {
			t.Fatal("camera padding rejected boundary")
		}
		seen = false
		b.visit(s, int(p.x)+18, int(p.y), 1, 1, true, false, func(v riverHiveBeePose) { seen = seen || v == p })
		if seen {
			t.Fatal("camera padding retained offscreen bee")
		}
	}
}

func TestRiverHiveBeesSeededActualPlotAndReturnOnRemoval(t *testing.T) {
	s, h := hiveBeeFixture(1, 3)
	cell := r.At(24, 32)
	s.Fields[cell.ID()] = r.Plot{Planted: true}
	// A tilled empty tile must not become a target.
	s.Fields[r.At(24, 31).ID()] = r.Plot{}
	var a, b riverHiveBees
	before, _ := json.Marshal(s)
	seen := false
	for tick := 0; tick < 400; tick++ {
		a.update(s, tick, h, false)
		b.update(s, tick, h, false)
		if !slices.Equal(hiveBeePoses(&a, s, false, false), hiveBeePoses(&b, s, false, false)) {
			t.Fatal("same deterministic input diverged")
		}
		for _, slot := range a.bees[:a.n] {
			if slot.target >= 0 && slot.target != cell.ID() {
				t.Fatal("invalid target")
			}
			if slot.target == cell.ID() && slot.phase == 1 {
				seen = true
			}
		}
		if seen {
			break
		}
	}
	if !seen {
		t.Fatal("did not find nearby planted crop")
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("game state modified")
	}
	// Choose the active route and remove its exact crop between index refreshes.
	j := -1
	for i, slot := range a.bees[:a.n] {
		if slot.target == cell.ID() && slot.phase == 1 {
			j = i
			break
		}
	}
	old := a.bees[j]
	delete(s.Fields, cell.ID())
	a.update(s, a.tick+1, h, false)
	now := a.bees[j]
	if now.target != -1 || now.phase != 3 || now.carry {
		t.Fatal("stale crop not cleared", now)
	}
	if math.Hypot(old.pos.X-now.pos.X, old.pos.Y-now.pos.Y) > 4 {
		t.Fatal("return teleported", old.pos, now.pos)
	}
}

func TestRiverHiveBeesNoCropsSmoothFallbackAndNoDrawAlloc(t *testing.T) {
	s, h := hiveBeeFixture(1, 5)
	var b riverHiveBees
	b.update(s, 0, h, false)
	last := hiveBeePoses(&b, s, false, false)
	moved := false
	for tick := 1; tick < 600; tick++ {
		b.update(s, tick, h, false)
		a := hiveBeePoses(&b, s, false, false)
		for i, p := range a {
			d := math.Hypot(last[i].x-p.x, last[i].y-p.y)
			if d > 4 {
				t.Fatalf("tick %d bee %d jumped %.2f", tick, i, d)
			}
			if p.row != 0 {
				t.Fatal("fallback generated pollen")
			}
			moved = moved || d > .01
		}
		last = a
	}
	if !moved {
		t.Fatal("empty crop fallback remained static")
	}
	tick := b.tick
	count := 0
	alloc := testing.AllocsPerRun(100, func() {
		b.visit(s, 0, 0, r.Cols*r.Tile, r.Rows*r.Tile, false, false, func(_ riverHiveBeePose) { count++ })
	})
	if alloc != 0 || count == 0 || tick != b.tick {
		t.Fatal("draw visit modified state or allocated", alloc)
	}
}

func TestRiverHiveBeesSortedProjectionAndWorldSwitch(t *testing.T) {
	s, h := hiveBeeFixture(100, 5)
	var a, b riverHiveBees
	a.update(s, 0, h, false)
	slices.Reverse(h)
	b.update(s, 0, h, false)
	if !slices.Equal(hiveBeePoses(&a, s, false, false), hiveBeePoses(&b, s, false, false)) {
		t.Fatal("order changes selection")
	}
	o := r.New()
	if len(hiveBeePoses(&a, o, false, false)) != 0 {
		t.Fatal("old world leaked")
	}
	a.update(o, 0, nil, false)
	if a.n != 0 {
		t.Fatal("owner change failed")
	}
}

func BenchmarkRiverHiveBeesUpdateDense100(b *testing.B) {
	s, h := hiveBeeFixture(100, 7)
	for i := 0; i < r.Size; i++ {
		s.Fields[i] = r.Plot{Planted: true}
	}
	var fx riverHiveBees
	fx.update(s, 0, h, false)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fx.update(s, i+1, h, false)
	}
}
func BenchmarkRiverHiveBeesVisitDense100(b *testing.B) {
	s, h := hiveBeeFixture(100, 7)
	var fx riverHiveBees
	fx.update(s, 0, h, false)
	n := 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fx.visit(s, 0, 0, r.Cols*r.Tile, r.Rows*r.Tile, false, false, func(_ riverHiveBeePose) { n++ })
	}
	if n == 0 {
		b.Fatal("empty")
	}
}

func TestRiverHiveBeesCapKeepsNearbyWholeGroups(t *testing.T) {
	s, h := hiveBeeFixture(20, 7)
	near := r.At(100, 160).Center()
	s.Player = near
	h = append(h, riverHiveBeeSource{id: 999, anchor: near, door: near, count: 7})
	var b riverHiveBees
	b.update(s, 0, h, false)
	counts := map[uint64]int{}
	for _, slot := range b.bees[:b.n] {
		counts[slot.hive]++
	}
	if b.n != riverHiveBeeCap || counts[999] != 7 || len(counts) != 20 {
		t.Fatal("distant IDs starved nearby hive or partial group", counts)
	}
	for _, n := range counts {
		if n != 7 {
			t.Fatal("partial group", n)
		}
	}
	visible := 0
	b.visit(s, int(near.X)-32, int(near.Y)-32, 64, 64, false, false, func(_ riverHiveBeePose) { visible++ })
	if visible != 7 {
		t.Fatal("near high ID bees invisible", visible)
	}
	// Distance tie is resolved by stable ID, independent of source order.
	slices.Reverse(h)
	var other riverHiveBees
	other.update(s, 0, h, false)
	if !slices.Equal(hiveBeePoses(&b, s, false, false), hiveBeePoses(&other, s, false, false)) {
		t.Fatal("cap selection depends on source order")
	}
	// Mixed count fits whole groups and may leave 1–2 unused slots.
	h[0].count = 5
	b.update(s, 1, h, false)
	counts = map[uint64]int{}
	for _, slot := range b.bees[:b.n] {
		counts[slot.hive]++
	}
	if counts[999] != 5 || b.n > riverHiveBeeCap {
		t.Fatal("mixed capacity", counts)
	}
	for id, n := range counts {
		if id == 999 && n != 5 || id != 999 && n != 7 {
			t.Fatal("partial mixed group", id, n)
		}
	}
}
