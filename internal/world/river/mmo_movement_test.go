package river

import (
	"image"
	"math"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func TestMMOFarmSweepThinPostWaterAndPlacement(t *testing.T) {
	s := New()
	if s.FarmSweepClear(world.Vec{X: math.NaN(), Y: 1}, s.Player) || !s.FarmSweepClear(s.Player, s.Player.Add(world.Vec{X: 1, Y: 1})) {
		t.Fatal("nonfinite accepted or clear diagonal rejected")
	}
	// Find a real water boundary with a walkable adjacent tile, not a
	// synthetic solid rectangle. Sweeping from adjacent grass into the
	// water must fail even when the requested endpoint is far into it.
	shore := false
	for row := 1; row < Rows-1 && !shore; row++ {
		for col := 1; col < Cols-1 && !shore; col++ {
			p := At(row, col)
			if Land(p) != Water && Land(p) != Falls {
				continue
			}
			if s.Fits(p.Center()) {
				continue
			}
			for _, d := range []Cell{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				q := p.Add(d.Row, d.Col)
				if s.Fits(q.Center()) {
					if s.FarmSweepClear(q.Center(), p.Center()) {
						t.Fatal("water cross accepted")
					}
					shore = true
					break
				}
			}
		}
	}
	if !shore {
		t.Fatal("no real shore witness")
	}
	// Place a genuine fence using the standard build API. Find a segment
	// crossing its physical rail/post where both endpoint soles are free,
	// proving a point-only anti-tunneling check would be insufficient.
	var a, b, contact world.Vec
	found := false
	for row := 55; row <= 58 && !found; row++ {
		for col := 91; col <= 94 && !found; col++ {
			o := Object{Kind: Fence, Foot: At(row, col)}
			if s.Place(o, -1, false) != "" {
				continue
			}
			if s.Place(o, -1, true) != "" {
				continue
			}
			i := s.Index(o.Foot)
			if i < 0 {
				t.Fatal("placed fence missing")
			}
			s.CollisionRects(i, func(rect image.Rectangle) bool {
				for y := rect.Min.Y; y < rect.Max.Y; y++ {
					a = world.Vec{X: float64(rect.Min.X - 8), Y: float64(y)}
					b = world.Vec{X: float64(rect.Max.X + 8), Y: float64(y)}
					contact = world.Vec{X: float64(rect.Min.X + rect.Dx()/2), Y: float64(y)}
					if s.FarmSweepClear(a, a) && s.FarmSweepClear(b, b) && !s.FarmSweepClear(a, b) {
						// Slightly diagonal endpoints on opposite sides of the same
						// physical rail must also be blocked, not tunnel point-to-point.
						diagonal := b.Add(world.Vec{Y: 1})
						if s.FarmSweepClear(diagonal, diagonal) && s.FarmSweepClear(a, diagonal) {
							t.Fatal("diagonal sweep tunneled through narrow post")
						}
						found = true
						return false
					}
				}
				return true
			})
			if !found {
				// Restore via ordinary remove; no save or player changes.
				if !s.Remove(i) {
					t.Fatal("remove fixture fence")
				}
				continue
			}
			// Cached pre-placement state must not be used for a new revision.
			// Check actual live pose cannot be covered by a new fence.
			if !s.Remove(i) {
				t.Fatal("remove fence")
			}
			if !s.FarmSweepClear(a, b) || !s.FarmSweepClear(contact, contact) {
				t.Fatal("pre-placement path unexpectedly blocked")
			}
			old := s.Player
			s.Player = contact
			if s.Place(o, -1, true) == "" {
				t.Fatal("placement covered authoritative player")
			}
			s.Player = old
		}
	}
	if !found {
		t.Fatal("no thin post sweep witness")
	}
}
