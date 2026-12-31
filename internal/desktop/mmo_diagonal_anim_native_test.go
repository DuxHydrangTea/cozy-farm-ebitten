//go:build !js

package desktop

import (
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

func TestMMOAxisAndStickDirectionsNoBlocking(t *testing.T) {
	cases := []struct {
		name                 string
		up, down, left, right bool
		want                 protocol.Direction
	}{
		{"neutral", false, false, false, false, protocol.DirectionStop},
		{"up", true, false, false, false, protocol.DirectionUp},
		{"down", false, true, false, false, protocol.DirectionDown},
		{"left", false, false, true, false, protocol.DirectionLeft},
		{"right", false, false, false, true, protocol.DirectionRight},
		{"up_left", true, false, true, false, protocol.DirectionUpLeft},
		{"up_right", true, false, false, true, protocol.DirectionUpRight},
		{"down_left", false, true, true, false, protocol.DirectionDownLeft},
		{"down_right", false, true, false, true, protocol.DirectionDownRight},
		{"up_down_cancel_allows_right", true, true, false, true, protocol.DirectionRight},
		{"left_right_cancel_allows_up", true, false, true, true, protocol.DirectionUp},
		{"all_cancel", true, true, true, true, protocol.DirectionStop},
	}
	for _, tc := range cases {
		if got := mmoAxisDirection(tc.up, tc.down, tc.left, tc.right); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	if got := mmoStickDirection(0.12, 0.12); got != protocol.DirectionStop {
		t.Fatalf("radial deadzone failed: got %q", got)
	}
	if got := mmoStickDirection(0.7, -0.7); got != protocol.DirectionUpRight {
		t.Fatalf("diagonal stick failed: got %q", got)
	}
	if got := mmoStickDirection(-0.9, 0.1); got != protocol.DirectionLeft {
		t.Fatalf("cardinal stick failed: got %q", got)
	}
}

func TestMMOWalkAnimPreventsSpriteFlickerAndFacingFlip(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }

	var anim mmoWalkAnim
	anim.recordInput(protocol.DirectionUpRight, true, at(0))

	// Frame 1: predicted moving smoothly.
	w1, s1, f1 := anim.step(at(16), 1.75, true, protocol.DirectionUpRight, true, true, false)
	if !w1 || s1 <= 0 || f1 != protocol.DirectionUpRight {
		t.Fatalf("frame 1: walk=%v stride=%f facing=%q", w1, s1, f1)
	}

	// Frame 2: 1-frame fallback (predicted=false, dist=0, stale facing=Left, visualMoving=false).
	// Must keep walking, advance stride without resetting to 0, and NOT snap facing back to Left!
	w2, s2, f2 := anim.step(at(33), 0, false, protocol.DirectionLeft, false, false, true)
	if !w2 {
		t.Fatal("frame 2: walk dropped to false during 1-frame fallback while holding key")
	}
	if s2 <= s1 {
		t.Fatalf("frame 2: stride reset or stalled (%f -> %f)", s1, s2)
	}
	if f2 != protocol.DirectionUpRight {
		t.Fatalf("frame 2: facing flipped backwards to stale %q, want %q", f2, protocol.DirectionUpRight)
	}

	// Frame 3: back to predicted=true; stride must continue from s2, not reset to 0.
	w3, s3, f3 := anim.step(at(50), 1.75, true, protocol.DirectionUpRight, true, true, false)
	if !w3 || s3 <= s2 || f3 != protocol.DirectionUpRight {
		t.Fatalf("frame 3: walk=%v stride=%f (prev %f) facing=%q", w3, s3, s2, f3)
	}

	// Frame 4: release key -> stop immediately with zero idle delay.
	anim.recordInput(protocol.DirectionStop, true, at(66))
	w4, s4, _ := anim.step(at(66), 0, false, protocol.DirectionUpRight, false, true, true)
	if w4 || s4 != 0 {
		t.Fatalf("release key: expected immediate idle (walk=false, stride=0), got walk=%v stride=%f", w4, s4)
	}
}

func TestMMOSoftPresentationDiagonalAndHoldMoving(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	openAxis := func(a, b world.Vec) bool { return a.X == b.X || a.Y == b.Y }

	dx, dy := protocol.DirectionDownRight.StepDelta(prediction.StepPixels)
	a := world.Vec{X: 100, Y: 100}
	b := world.Vec{X: 100 + dx, Y: 100 + dy}
	c := world.Vec{X: 100 + 2*dx, Y: 100 + 2*dy}

	if !softAuthorityEdge(protocol.DirectionDownRight, a, b, 1, 2, openAxis) {
		t.Fatal("expected diagonal authority edge to be accepted")
	}
	// Transverse jump (moving up_right while facing down_right) must still be rejected.
	if softAligned(protocol.DirectionDownRight, a, world.Vec{X: 105, Y: 95}) {
		t.Fatal("expected transverse jump to be rejected by softAligned")
	}

	var soft mmoSoftPresentation
	soft.begin(protocol.DirectionDownRight)
	if _, ok := soft.sample(at(16), prediction.Visual{Position: c, Facing: protocol.DirectionDownRight, Moving: true}, true, openAxis); !ok {
		t.Fatal("expected initial diagonal sample")
	}
	if !soft.prepare(at(33), a, b, at(0), true, openAxis) {
		t.Fatal("expected soft.prepare to accept diagonal hold")
	}
	// While paused waiting for authority catchup, Moving must remain true (no Idle flash!).
	held, ok := soft.sample(at(50), prediction.Visual{}, false, openAxis)
	if !ok || !held.Moving || held.Position != c {
		t.Fatalf("expected held diagonal sample with Moving=true at %v, got ok=%v vis=%+v", c, ok, held)
	}
}
