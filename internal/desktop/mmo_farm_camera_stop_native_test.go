//go:build !js

package desktop

import (
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Reproduce the two reported Windows camera gaps; positions are from
// the disposable QA route, not an account save. Reconstruct the preceding
// filter at its actual drawn origin, with the goal at the observed feet.
func TestMMOFarmStopWindowsGapSeeds(t *testing.T) {
	now := time.Unix(1700000000, 0)
	scope := mmoFarmCameraScope{session: 1}
	for _, tc := range []struct {
		name       string
		prev, next world.Vec
		cameraX    int
		held       protocol.Direction
		delta      time.Duration
		recenter   bool
	}{
		{"hold-release-37px", world.Vec{X: 504.747, Y: 586.692}, world.Vec{X: 504.747, Y: 586.692}, 406, protocol.DirectionStop, 35800 * time.Microsecond, true},
		{"release-50px", world.Vec{X: 600.742, Y: 586.692}, world.Vec{X: 601.893, Y: 586.692}, 514, protocol.DirectionRight, 38400 * time.Microsecond, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			center := world.Vec{X: float64(tc.cameraX+640) / 2, Y: tc.prev.Y}
			c := mmoFarmCameraRuntime{
				scope: scope, frame: 1, at: now, have: true, focused: true, held: tc.held, recenter: tc.recenter,
				follow: riverFollow{ready: true, last: tc.prev, goal: tc.prev, center: center},
				drawn:  mmoFarmCameraPixels(tc.prev, center),
			}
			old := c.follow
			old.advanceElapsed(tc.next, tc.delta.Seconds())
			oldDraw := mmoFarmCameraPixels(tc.next, old.center)
			oldStep := absRiver(oldDraw.x - c.drawn.x)
			if oldStep < 15 {
				t.Fatal("did not construct the reported catch-up gap", oldStep)
			}
			before := c.drawn
			got := c.presentMotion(scope, tc.next, 2, now.Add(tc.delta), true, false, protocol.DirectionStop)
			step := absRiver(got.x - before.x)
			if step > 4 || step < 1 || got.px != int(math.Round(2*tc.next.X)) || !c.recenter {
				t.Fatal("Stop failed visible step cap", step, got, c.recenter)
			}
			if got.worldAt(got.px-got.x, got.py-got.y) != (world.Vec{X: float64(got.px) / 2, Y: float64(got.py) / 2}) {
				t.Fatal("click origin mismatches Draw")
			}
			t.Logf("reconstructed release: camera %d -> %d display px; world feet exact", oldStep, step)
		})
	}
}

func TestMMOFarmStopRateLimitAndSettle(t *testing.T) {
	now := time.Unix(1700000000, 0)
	scope := mmoFarmCameraScope{session: 1}
	for _, tc := range []struct {
		dir  protocol.Direction
		axis world.Vec
	}{
		{protocol.DirectionRight, world.Vec{X: 1}},
		{protocol.DirectionLeft, world.Vec{X: -1}},
		{protocol.DirectionDown, world.Vec{Y: 1}},
		{protocol.DirectionUp, world.Vec{Y: -1}},
	} {
		t.Run(string(tc.dir), func(t *testing.T) {
			for _, hz := range []int{30, 60, 144} {
				p := world.Vec{X: 1000.27, Y: 850.24}
				center := p.Sub(tc.axis.Scale(25)) // 50 display px held offset
				c := mmoFarmCameraRuntime{
					scope: scope, frame: 1, at: now, have: true, focused: true, held: tc.dir,
					follow: riverFollow{ready: true, last: p, goal: p, center: center},
					drawn:  mmoFarmCameraPixels(p, center),
				}
				ideal := mmoFarmCameraPixels(p, p)
				var maxStep, settled int
				prev := c.drawn
				for i := 1; i <= hz*2; i++ {
					tm := now.Add(time.Duration(i) * time.Second / time.Duration(hz))
					got := c.presentMotion(scope, p, i+1, tm, true, false, protocol.DirectionStop)
					step := max(absRiver(got.x-prev.x), absRiver(got.y-prev.y))
					maxStep = max(maxStep, step)
					if step > int(math.Ceil(mmoFarmRecenterPixelsPerSecond/float64(hz))) {
						t.Fatalf("%d Hz recenter burst %dpx", hz, step)
					}
					if got.px != ideal.px || got.py != ideal.py {
						t.Fatal("Stop moved the actual foot")
					}
					if absRiver(got.x-ideal.x) > absRiver(prev.x-ideal.x) || absRiver(got.y-ideal.y) > absRiver(prev.y-ideal.y) {
						t.Fatal("recenter overshot")
					}
					if got == ideal && settled == 0 {
						settled = i
					}
					if settled != 0 && got != ideal {
						t.Fatal("settled pixel oscillated")
					}
					old := c.follow
					if next := c.presentMotion(scope, p, i+1, tm.Add(time.Microsecond), true, false, protocol.DirectionStop); next != got || c.follow != old {
						t.Fatal("extra Draw integrated recenter")
					}
					prev = got
				}
				if settled == 0 || float64(settled)/float64(hz) > 1.2 {
					t.Fatalf("%d Hz camera failed settle within 1.2s", hz)
				}
				t.Logf("%dHz 50px debt: peak %dpx, settle %.3fs", hz, maxStep, float64(settled)/float64(hz))
			}
		})
	}
}

func TestMMOFarmStopSkippedDrawReverseAndEdge(t *testing.T) {
	now := time.Unix(1700000000, 0)
	scope := mmoFarmCameraScope{session: 1}
	p := world.Vec{X: 1000, Y: 850}
	center := p.Sub(world.Vec{X: 25})
	c := mmoFarmCameraRuntime{scope: scope, frame: 1, at: now, have: true, focused: true, held: protocol.DirectionRight,
		follow: riverFollow{ready: true, last: p, goal: p, center: center}, drawn: mmoFarmCameraPixels(p, center)}
	// Release can occur between Draws of the same Update; it must not
	// lose the Stop latch and release 50px of debt on the next Update.
	before := c.drawn
	if got := c.presentMotion(scope, p, 1, now.Add(time.Microsecond), true, false, protocol.DirectionStop); got != before || !c.recenter {
		t.Fatal("same Update release", got)
	}
	next := c.presentMotion(scope, p, 2, now.Add(5*time.Second), true, false, protocol.DirectionStop)
	if absRiver(next.x-before.x) > 4 {
		t.Fatal("long Draw gap burst", before, next)
	}
	before = next
	// New leftward movement while the prior rightward debt remains:
	// camera's old-axis motion is uncommanded and still speed limited.
	p.X -= 1.2
	next = c.presentMotion(scope, p, 3, now.Add(5*time.Second+40*time.Millisecond), true, false, protocol.DirectionLeft)
	if next.x-before.x > 4 || c.recenter || c.held != protocol.DirectionLeft {
		t.Fatal("immediate reversal released debt", before, next)
	}
	// Perpendicular catch-up while a new axis is held is also capped.
	before = next
	p.Y -= 1.2
	next = c.presentMotion(scope, p, 4, now.Add(5*time.Second+80*time.Millisecond), true, false, protocol.DirectionUp)
	if absRiver(next.x-before.x) > 4 {
		t.Fatal("perpendicular recenter burst", before, next)
	}
	// A genuine map-edge/scope reanchor still bypasses the cap.
	scope.session++
	p = world.Vec{X: 8, Y: 8}
	next = c.presentMotion(scope, p, 5, now.Add(5*time.Second+90*time.Millisecond), true, false, protocol.DirectionStop)
	if next.x != 0 || next.y != -mmoFarmHUDHeight || c.recenter {
		t.Fatal("map scope snap changed", next)
	}
	// Bound the opposite edge and verify Stop stays at the actual clamp.
	scope.session++
	p = world.Vec{X: float64(r.Cols*r.Tile - 8), Y: float64(r.Rows*r.Tile - 8)}
	next = c.presentMotion(scope, p, 6, now.Add(5*time.Second+100*time.Millisecond), true, false, protocol.DirectionDown)
	before = next
	next = c.presentMotion(scope, p, 7, now.Add(5*time.Second+133*time.Millisecond), true, false, protocol.DirectionStop)
	if next != before || next.x != 2*r.Cols*r.Tile-1280 || next.y != 2*r.Rows*r.Tile-mmoFarmWorldBottom {
		t.Fatal("edge Stop changed", next)
	}
}

func TestMMOFarmRecenterPreservesForwardTracking(t *testing.T) {
	a := world.Vec{X: 100, Y: 100}
	if got := limitMMOFarmRecenter(a, world.Vec{X: 110, Y: 100}, protocol.DirectionRight, 1.0/60); got.X != 110 {
		t.Fatal("forward filter slowed", got)
	}
	if got := limitMMOFarmRecenter(a, world.Vec{X: 90, Y: 110}, protocol.DirectionRight, 10); world.Dist2(a, got) > 4.00001 {
		t.Fatal("uncommanded vector not capped", got)
	}
}
