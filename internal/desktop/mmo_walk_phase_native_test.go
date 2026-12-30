//go:build !js

package desktop

import (
	"math"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

func TestOnWalkPhaseContinuousAcrossPredictionHoldAndFallback(t *testing.T) {
	for _, held := range []protocol.Direction{protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionLeft, protocol.DirectionRight, protocol.DirectionUpLeft, protocol.DirectionUpRight, protocol.DirectionDownLeft, protocol.DirectionDownRight} {
		t.Run(string(held), func(t *testing.T) {
			var w mmoWalkPhase
			dx, dy := protocol.DirectionVector(held)
			face := protocol.FacingDirection(held)
			p := world.Vec{X: 100, Y: 100}
			walk, stride, facing := w.present(1, p, face, false, false, protocol.DirectionStop, true)
			if walk || stride != 0 {
				t.Fatal("initial idle")
			}
			step := world.Vec{X: dx * 5, Y: dy * 5}
			p = p.Add(step)
			walk, stride, facing = w.present(1, p, face, true, true, held, true)
			if !walk || math.Abs(stride-5) > 1e-9 || facing != face {
				t.Fatal("first step", walk, stride, facing)
			}
			// Private leg briefly holds and fallback has zero displacement.
			for range 5 {
				a, b, c := w.present(1, p, face, false, true, held, true)
				if !a || b != stride || c != face {
					t.Fatal("flicker on held sample", a, b, c)
				}
			}
			p = p.Add(step)
			a, b, _ := w.present(1, p, face, true, true, held, true)
			if !a || math.Abs(b-10) > 1e-9 {
				t.Fatal("phase restart", a, b)
			}
			p = p.Sub(step.Scale(.25))
			a, b, _ = w.present(1, p, face, true, true, held, true)
			if !a || math.Abs(b-10) > 1e-9 {
				t.Fatal("correction advanced animation", a, b)
			}
			// A real Stop and hard scope/focus changes must genuinely retire the pose.
			a, b, _ = w.present(1, p, face, false, false, protocol.DirectionStop, true)
			if a || b != 0 {
				t.Fatal("stop failed", a, b)
			}
			a, b, _ = w.present(2, p.Add(step), face, true, true, held, true)
			if !a || b != 0 {
				t.Fatal("new scope reused stride", a, b)
			}
			a, b, _ = w.present(2, p.Add(step), face, true, true, held, false)
			if a || b != 0 {
				t.Fatal("unfocused walk", a, b)
			}
		})
	}
}
