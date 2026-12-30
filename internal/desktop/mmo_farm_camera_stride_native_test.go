//go:build !js

package desktop

import (
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func spriteAxis(c riverCamera, d protocol.Direction) int {
	switch d {
	case protocol.DirectionRight:
		return c.px - c.x
	case protocol.DirectionLeft:
		return c.x - c.px
	case protocol.DirectionDown:
		return c.py - c.y
	default:
		return c.y - c.py
	}
}

func TestMMOFarmScreenFeetHeldHighWater(t *testing.T) {
	for _, tc := range []struct {
		dir  protocol.Direction
		step world.Vec
	}{
		{protocol.DirectionRight, world.Vec{X: 1}},
		{protocol.DirectionLeft, world.Vec{X: -1}},
		{protocol.DirectionDown, world.Vec{Y: 1}},
		{protocol.DirectionUp, world.Vec{Y: -1}},
	} {
		t.Run(string(tc.dir), func(t *testing.T) {
			for _, hz := range []int{30, 60, 144} {
				var legacy, got mmoFarmCameraRuntime
				scope := mmoFarmCameraScope{session: 1}
				now := time.Unix(1700000000, 0)
				p := world.Vec{X: 900.23, Y: 800.26}
				first := got.presentMotion(scope, p, 0, now, true, false, tc.dir)
				legacy.present(scope, p, 0, now, true, false)
				peak, oldPeak := spriteAxis(first, tc.dir), spriteAxis(first, tc.dir)
				var maxRetreat, maxOldRetreat, maxSingle int
				previous := peak
				// The Windows trace contained both fixed-feet holds
				// and positive feet deltas smaller than camera catch-up.
				// Exercise both with repeated (non-integral) 50ms legs.
				for i := 1; i <= hz*3; i++ {
					now = now.Add(time.Second / time.Duration(hz))
					switch i % 6 {
					case 0, 1:
						p = p.Add(tc.step.Scale(6.3))
					case 2:
						p = p.Add(tc.step.Scale(.15))
					}
					old := legacy.present(scope, p, i, now, true, false)
					c := got.presentMotion(scope, p, i, now, true, false, tc.dir)
					a, b := spriteAxis(c, tc.dir), spriteAxis(old, tc.dir)
					maxRetreat = max(maxRetreat, peak-a)
					maxSingle = max(maxSingle, previous-a)
					maxOldRetreat = max(maxOldRetreat, oldPeak-b)
					peak, oldPeak, previous = max(peak, a), max(oldPeak, b), a
					if c.px != int(math.Round(2*p.X)) || c.py != int(math.Round(2*p.Y)) ||
						c.x < 0 || c.x > 2*r.Cols*r.Tile-1280 || c.y < -mmoFarmHUDHeight || c.y > 2*r.Rows*r.Tile-mmoFarmWorldBottom {
						t.Fatal("camera changed feet or bounds", c, p)
					}
					if c.worldAt(c.px-c.x, c.py-c.y) != (world.Vec{X: float64(c.px) / 2, Y: float64(c.py) / 2}) {
						t.Fatal("pointer origin no longer matches Draw")
					}
					// Additional Draw on same Update does not integrate filter.
					before := got.follow
					again := got.presentMotion(scope, p, i, now.Add(time.Microsecond), true, false, tc.dir)
					if before != got.follow || c != again {
						t.Fatal("double Draw advanced", c, again)
					}
				}
				if maxRetreat > 1 || maxSingle > 1 || maxOldRetreat <= 2 {
					t.Fatalf("%dHz max single=%d cumulative=%d legacy=%d", hz, maxSingle, maxRetreat, maxOldRetreat)
				}
				t.Logf("%dHz legacy cumulative retreat %d -> %dpx, max candidate single %dpx", hz, maxOldRetreat, maxRetreat, maxSingle)
				// Stop does not snap immediately to a new center; it
				// restores the normal bounded elapsed follow.
				prior := got.drawn
				next := got.presentMotion(scope, p, hz*3+1, now.Add(time.Second/time.Duration(hz)), true, false, protocol.DirectionStop)
				ideal := mmoFarmCameraPixels(p, p)
				if prior != ideal && next == ideal && math.Abs(float64(spriteAxis(prior, tc.dir)-spriteAxis(ideal, tc.dir))) > 2 {
					t.Fatal("Stop snapped rather than eased", prior, next)
				}
				for i := 2; i <= hz*2; i++ {
					next = got.presentMotion(scope, p, hz*3+i, now.Add(time.Duration(i)*time.Second/time.Duration(hz)), true, false, protocol.DirectionStop)
				}
				if next != ideal {
					t.Fatal("Stop failed to recenter", next, ideal)
				}
			}
		})
	}
}

func TestMMOFarmScreenFeetCorrectionFocusScopeAndEdge(t *testing.T) {
	now := time.Unix(1700000000, 0)
	scope := mmoFarmCameraScope{session: 1}
	var c mmoFarmCameraRuntime
	pos := world.Vec{X: 800, Y: 800}
	c.presentMotion(scope, pos, 1, now, true, false, protocol.DirectionRight)
	pos.X += 7
	c.presentMotion(scope, pos, 2, now.Add(time.Second/60), true, false, protocol.DirectionRight)
	// Genuine world correction is preserved and rebases the guard.
	pos.X -= 3
	v := c.presentMotion(scope, pos, 3, now.Add(2*time.Second/60), true, false, protocol.DirectionRight)
	if v.px != int(math.Round(2*pos.X)) || c.peak != spriteAxis(v, protocol.DirectionRight) {
		t.Fatal("correction concealed")
	}
	pos.X += 100
	v = c.presentMotion(scope, pos, 4, now.Add(3*time.Second/60), true, false, protocol.DirectionRight)
	if v != mmoFarmCameraPixels(pos, pos) {
		t.Fatal("teleport camera not reset")
	}
	pos.X += 2
	v = c.presentMotion(scope, pos, 5, now.Add(4*time.Second/60), false, false, protocol.DirectionRight)
	if v != mmoFarmCameraPixels(pos, pos) || c.held != protocol.DirectionStop {
		t.Fatal("focus reset")
	}
	pos.Y += 4
	v = c.presentMotion(scope, pos, 6, now.Add(5*time.Second/60), true, false, protocol.DirectionDown)
	if v != mmoFarmCameraPixels(pos, pos) {
		t.Fatal("refocus reset")
	}
	scope.session++
	pos = world.Vec{X: 8, Y: 8}
	v = c.presentMotion(scope, pos, 7, now.Add(6*time.Second/60), true, false, protocol.DirectionLeft)
	if v.x != 0 || v.y != -mmoFarmHUDHeight {
		t.Fatal("scope/edge reset", v)
	}
	pos = world.Vec{X: float64(r.Cols*r.Tile - 8), Y: float64(r.Rows*r.Tile - 8)}
	v = c.presentMotion(scope, pos, 8, now.Add(7*time.Second/60), true, true, protocol.DirectionDown)
	if v.x != 2*r.Cols*r.Tile-1280 || v.y != 2*r.Rows*r.Tile-mmoFarmWorldBottom {
		t.Fatal("map edge", v)
	}
}

func TestMMOFarmWalkVisualPhaseAcrossHoldFallbackAndStop(t *testing.T) {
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
			var w mmoFarmWalkVisual
			scope := mmoFarmCameraScope{session: 1}
			v := prediction.Visual{Position: world.Vec{X: 800, Y: 800}, Facing: tc.dir, Moving: true}
			p := client.FarmPose{Facing: tc.dir, Moving: true}
			if walk, s := w.present(scope, v, p, tc.dir, true, false); !walk || s != 0 {
				t.Fatal(walk, s)
			}
			v.Position = v.Position.Add(tc.axis.Scale(23))
			if walk, s := w.present(scope, v, p, tc.dir, true, false); !walk || s != 23 {
				t.Fatal("phase", walk, s)
			}
			v.Moving = false
			for range 12 {
				if walk, s := w.present(scope, v, p, tc.dir, true, false); !walk || s != 23 {
					t.Fatal("short hold reset phase", walk, s)
				}
			}
			// Legacy fallback may correct backwards without advancing
			// the stride, or continue forward using the same accumulator.
			v.Moving = true
			v.Position = v.Position.Add(tc.axis.Scale(-2))
			if walk, s := w.present(scope, v, p, tc.dir, true, false); !walk || s != 23 {
				t.Fatal("correction counted", walk, s)
			}
			v.Position = v.Position.Add(tc.axis.Scale(12))
			if walk, s := w.present(scope, v, p, tc.dir, true, false); !walk || s != 35 {
				t.Fatal("fallback reset phase", walk, s)
			}
			v.Moving = false
			p.Moving = false
			if walk, s := w.present(scope, v, p, tc.dir, true, false); walk || s != 0 {
				t.Fatal("wall/real stop still walking", walk, s)
			}
			v.Moving = true
			p.Moving = true
			v.Position = v.Position.Add(tc.axis.Scale(4))
			if walk, s := w.present(scope, v, p, tc.dir, true, false); !walk || s != 4 {
				t.Fatal("restart phase", walk, s)
			}
			if walk, s := w.present(scope, v, p, tc.dir, false, false); walk || s != 0 {
				t.Fatal("focus loss", walk, s)
			}
			if walk, s := w.present(scope, v, p, tc.dir, true, false); !walk || s != 0 {
				t.Fatal("focus regain", walk, s)
			}
			scope.session++
			v.Position = v.Position.Add(tc.axis.Scale(7))
			if walk, s := w.present(scope, v, p, tc.dir, true, false); !walk || s != 0 {
				t.Fatal("scope reset", walk, s)
			}
		})
	}
}

func TestMMOFarmScreenFeetFreshWriterIntentOnly(t *testing.T) {
	m := mmoMovementUI{socket: &client.FarmSocket{}, renderInput: protocol.DirectionRight, renderInputFrame: 13}
	if m.presentationDirection(13, true) != protocol.DirectionRight ||
		m.presentationDirection(14, true) != protocol.DirectionStop ||
		m.presentationDirection(13, false) != protocol.DirectionStop {
		t.Fatal("stale/focus direction reused")
	}
	m.renderInput = protocol.DirectionStop
	if m.presentationDirection(13, true) != protocol.DirectionStop {
		t.Fatal("real Stop not released")
	}
	m.socket = nil
	m.renderInput = protocol.DirectionLeft
	if m.presentationDirection(13, true) != protocol.DirectionStop {
		t.Fatal("disconnected intent reused")
	}
}
