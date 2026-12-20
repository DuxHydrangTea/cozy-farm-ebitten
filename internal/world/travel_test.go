package world

import "testing"

// Exercise the same collision and nearest-target path as the actual controller:
// there is no teleport until the nearest actionable object is the respective gate.
func TestWalkFarmTownFarmWithoutCrossingSolids(t *testing.T) {
	a, p := Farm, FarmStart
	walk := func(to Vec) {
		t.Helper()
		const stride = 230.0 / 60
		for frame := 0; frame < 1400; frame++ {
			axis := func(from, to float64) float64 {
				if to-from > stride {
					return stride
				}
				if from-to > stride {
					return -stride
				}
				return to - from
			}
			if Dist2(p, to) < 0.0000001 {
				return
			}
			next := Slide(a, p, Vec{axis(p.X, to.X), axis(p.Y, to.Y)})
			if next == p {
				t.Fatalf("blocked at %v on way to %v", p, to)
			}
			p = next
		}
		t.Fatal("route did not converge")
	}
	target := func(want Target) {
		t.Helper()
		if g := TargetAt(a, p, nil, 6, false); g != want {
			t.Fatalf("area=%d position=%v got %v want %v", a, p, g, want)
		}
	}
	// Walking due east from the initial position hits the west fence; recover via the main road north of it.
	walk(Vec{310, 420})
	hit := Slide(a, p, Vec{60, 0})
	if hit.X > 335 {
		t.Fatal("expected blocked wrong turn", hit)
	}
	p = hit
	walk(Vec{p.X, 390})
	walk(Vec{1400, 390})
	walk(Vec{1400, 510})
	target(Target{KindGate, 0})
	a, p = Destination(a)
	if a != Town || p != TownStart {
		t.Fatal(a, p)
	}
	walk(Vec{420, 510})
	walk(Vec{420, 323})
	target(Target{KindStall, 0})
	walk(Vec{420, 510})
	walk(Vec{165, 510})
	target(Target{KindGate, 0})
	a, p = Destination(a)
	if a != Farm || p != FarmReturn {
		t.Fatal(a, p)
	}
	walk(Vec{1355, 390})
	walk(Vec{250, 390})
	walk(Vec{250, 325})
	target(Target{KindBed, 0})
}
