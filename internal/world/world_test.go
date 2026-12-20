package world

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-7 }

func TestOriginalWorldAnchorContract(t *testing.T) {
	if FarmStart != (Vec{285, 420}) || WorldW != 1600 || WorldH != 1000 || BedPos != (Vec{250, 300}) {
		t.Fatal("anchor drift")
	}
	if a, p := Destination(Farm); a != Town || p != (Vec{225, 510}) {
		t.Fatal(a, p)
	}
	if a, p := Destination(Town); a != Farm || p != (Vec{1355, 510}) {
		t.Fatal(a, p)
	}
	for _, pair := range []struct {
		a Area
		p Vec
		k Kind
		i int
	}{{Farm, BedPos, KindBed, 0}, {Farm, GateFarm, KindGate, 0}, {Town, GateTown, KindGate, 0}, {Farm, ProcessPos, KindProcess, 0}, {Farm, PenPos(2), KindPen, 2}, {Town, Stalls[4], KindStall, 4}, {Town, FestivalPos, KindFestivalBoard, 0}} {
		got := TargetAt(pair.a, pair.p, nil, 6, false)
		if got != (Target{pair.k, pair.i}) {
			t.Errorf("%v: %v", pair, got)
		}
	}
	if !ChestNear(Farm, ChestPos.Add(Vec{95, 0})) || ChestNear(Farm, ChestPos.Add(Vec{95.1, 0})) || ChestNear(Town, ChestPos) {
		t.Fatal("chest reach")
	}
}
func TestCollisionAndReach(t *testing.T) {
	p := Slide(Farm, BedPos.Add(Vec{0, 25}), Vec{0, -95})
	if p.Y < BedPos.Y-1 || TargetAt(Farm, p, nil, 6, false).Kind != KindBed {
		t.Fatal(p)
	}
	if p = Slide(Farm, BedPos.Add(Vec{0, -18}), Vec{0, 44}); p.Y <= BedPos.Y {
		t.Fatal("legacy escape", p)
	}
	p = Slide(Town, Stalls[0].Add(Vec{0, 35}), Vec{0, -74})
	if p.Y < Stalls[0].Y || TargetAt(Town, p, nil, 6, false).Kind != KindStall {
		t.Fatal(p)
	}
	if p = Slide(Farm, Vec{36, 36}, Vec{-100, -100}); p != (Vec{36, 36}) {
		t.Fatal(p)
	}
	if p = Slide(Town, FountainPos.Add(Vec{0, 55}), Vec{0, -150}); p.Y <= FountainPos.Y+24 {
		t.Fatal(p)
	}
	if p = Slide(Farm, PenPos(2).Add(Vec{0, 55}), Vec{0, -150}); p.Y <= PenPos(2).Y+23 {
		t.Fatal(p)
	}
}
func TestRailMaskAndOpenGates(t *testing.T) {
	for _, p := range []Vec{{328, 500}, {936, 584}, {520, 680}} {
		if !RailContains(p) {
			t.Errorf("missing rail at %v", p)
		}
	}
	for _, p := range []Vec{{936, 520}, {632, 680}, {632, 424}} {
		if RailContains(p) {
			t.Errorf("authored break blocked at %v", p)
		}
	}
	if RailMask(20, 42) != 3 || RailMask(58, 42) != 9 || RailMask(58, 30) != 1 || RailMask(36, 42) != 8 {
		t.Fatal("connectivity")
	}
	if p := Slide(Farm, Vec{900, 584}, Vec{80, 0}); p.X >= 932 {
		t.Fatal("crossed rail", p)
	}
	if p := Slide(Farm, Vec{900, 520}, Vec{80, 0}); !near(p.X, 980) {
		t.Fatal("east gap", p)
	}
	if p := Slide(Farm, Vec{632, 648}, Vec{0, 64}); !near(p.Y, 712) {
		t.Fatal("south gap", p)
	}
	if p := Slide(Farm, Vec{936, 584}, Vec{-42, 0}); p.X >= 910 {
		t.Fatal("legacy escape from rail", p)
	}
}
func TestSourceFieldGrid(t *testing.T) {
	if PlotPos(0, nil) != (Vec{360, 440}) || PlotPos(35, nil) != (Vec{904, 648}) || FieldCount != 592 {
		t.Fatal("field baseline")
	}
	for lvl, cap := range []int{6, 12, 20, 28, 36} {
		if PlotCapacity(lvl) != cap {
			t.Fatal(lvl)
		}
		for i := 0; i < 36; i++ {
			center := PlotPos(i, nil)
			want := i
			if i >= cap {
				want = 36 + FieldDefault(i)
			}
			for _, off := range []Vec{{-8, -8}, {7.75, -8}, {-8, 7.75}, {7.75, 7.75}, {}} {
				p := center.Add(off)
				if r := TargetAt(Farm, p, nil, cap, true); r != (Target{KindPlot, want}) {
					t.Fatalf("lv%d %+v: %v want %d", lvl, p, r, want)
				}
			}
			if RailContains(center) {
				t.Fatal("default cell in rail", i)
			}
		}
	}
	for _, p := range []Vec{{335.99, 432}, {352, 415.99}, {928, 440}, {904, 672}} {
		if _, ok := PlotAt(p, nil, 6); ok {
			t.Fatalf("outside %v", p)
		}
	}
	var l FieldLayout
	id := FieldID(41, 31)
	SetFieldSlotID(&l, 0, id)
	p := PlotPos(0, &l)
	if p != (Vec{664, 504}) || !ValidLayout(&l) || FieldCellIDForTarget(0, &l) != id {
		t.Fatal(l, p)
	}
	if picked := TargetAt(Farm, p, &l, 6, false); picked != (Target{KindPlot, 0}) {
		t.Fatal(picked)
	}
	if picked := TargetAt(Farm, Vec{360, 440}, &l, 6, false); picked.Index != 36+FieldDefault(0) {
		t.Fatal(picked)
	}
	SetFieldSlotID(&l, 1, id)
	if ValidLayout(&l) {
		t.Fatal("duplicate")
	}
	SetFieldSlotID(&l, 1, FieldDefault(1))
	SetFieldSlotID(&l, 0, FieldDefault(0))
	if l != (FieldLayout{}) || !ValidLayout(nil) {
		t.Fatal("default normalization")
	}
}
func TestMoveAndWeather(t *testing.T) {
	if WalkSpeed(true, true) != 126.5 || WalkSpeed(false, false) != 230 || WalkSpeed(false, true) != 310 {
		t.Fatal("speeds")
	}
	k := MoveVector(Vec{1, 1}, Vec{-.4, 0})
	if math.Abs(Dist2(k, Vec{})-1) > 1e-7 || MoveVector(Vec{}, Vec{-.4, 0}) != (Vec{-.4, 0}) {
		t.Fatal(k)
	}
	if !near(RainRoadSpeed(Farm, Vec{640, 390}, WalkingSpeed, true), 248.4) || RainRoadSpeed(Farm, Vec{640, 390}, WalkingSpeed, false) != 230 || RainRoadSpeed(Farm, Vec{130, 390}, WalkingSpeed, true) != 230 || RainRoadSpeed(Farm, Vec{640, 390}, 310, true) != 310 {
		t.Fatal("rain road")
	}
}
func TestCameraProjectionAndClamping(t *testing.T) {
	for _, v := range []struct{ w, h, zoom float64 }{{960, 600, 2}, {1280, 720, 2}, {1920, 1080, 3}} {
		if c := FitCamera(Vec{}, Vec{}, Vec{800, 500}, 0, v.w, v.h, v.w, v.h, false, true); c.Zoom != v.zoom {
			t.Fatal(c)
		}
	}
	for _, wide := range []bool{false, true} {
		for _, corner := range []Vec{{0, 0}, {1600, 1000}, {0, 1000}, {1600, 0}} {
			c := FitCamera(Vec{}, Vec{}, corner, 0, 963, 601, 1445, 902, wide, true)
			left, right := c.World(Vec{}), c.World(Vec{963, 601})
			if left.X < -0.0001 || left.Y < -0.0001 || right.X > 1600.0001 || right.Y > 1000.0001 {
				t.Fatal(c, left, right)
			}
			offset := c.Screen(Vec{})
			if !near(offset.X*1445/963, math.Round(offset.X*1445/963)) || !near(offset.Y*902/601, math.Round(offset.Y*902/601)) {
				t.Fatal("not pixel snapped", c)
			}
			p := Vec{361.25, 440.75}
			if Dist2(c.World(c.Screen(p)), p) > 1e-12 {
				t.Fatal("bad inverse")
			}
		}
	}
	var ends []Vec
	for _, hz := range []int{30, 60, 144} {
		start := Vec{700, 460}
		vel := Vec{160, 42}
		pos := start
		for i := 1; i <= hz; i++ {
			prev := start.Add(vel.Scale(float64(i-1) / float64(hz)))
			cur := start.Add(vel.Scale(float64(i) / float64(hz)))
			c := FitCamera(pos, prev, cur, 1/float64(hz), 960, 600, 960, 600, false, false)
			if c.Target.X < pos.X || c.Target.X >= cur.X {
				t.Fatal("overshoot", c)
			}
			pos = c.Target
		}
		ends = append(ends, pos)
	}
	if Dist2(ends[0], ends[1]) > 1e-7 || Dist2(ends[0], ends[2]) > 1e-7 {
		t.Fatal("frame-rate drift", ends)
	}
}
func TestFarmStartToPlotAndHouse(t *testing.T) {
	// Walk north of the west rail, then enter from above as in the live map.
	pos := FarmStart
	walk := func(to Vec) {
		t.Helper()
		pos = Slide(Farm, pos, to.Sub(pos))
		if Dist2(pos, to) > .0001 {
			t.Fatalf("blocked route %v expected %v", pos, to)
		}
	}
	walk(Vec{285, 395})
	walk(Vec{360, 395})
	walk(Vec{360, 440})
	if got := TargetAt(Farm, pos, nil, 6, false); got != (Target{KindPlot, 0}) {
		t.Fatal(got)
	}
	walk(Vec{360, 395})
	walk(Vec{250, 395})
	walk(Vec{250, 325})
	if got := TargetAt(Farm, pos, nil, 6, false); got.Kind != KindBed {
		t.Fatal(got)
	}
}
