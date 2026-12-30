//go:build !js

package desktop

import (
	"bytes"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"testing"
)

func legacyMMORefillPosition(v mmoFarmActionView) (r.Cell, bool) {
	s := v.state
	if s == nil || s.Can >= s.Capacity() {
		return r.Cell{}, false
	}
	read := *s
	read.Player = v.position
	best, bestD := r.Cell{}, 76.*76.+1
	found := false
	take := func(c r.Cell) {
		d := world.Dist2(c.Center(), v.position)
		if d < bestD {
			best, bestD, found = c, d, true
		}
	}
	for _, o := range s.Objects {
		if o.Kind == r.Well {
			d := o.Door()
			if d.Valid() && world.Dist2(d.Center(), v.position) <= 25*25 && read.Fits(d.Center()) {
				take(d)
			}
		}
	}
	row, col := int(v.position.Y)/r.Tile, int(v.position.X)/r.Tile
	for rr := row - 5; rr <= row+5; rr++ {
		for cc := col - 5; cc <= col+5; cc++ {
			c := r.At(rr, cc)
			if read.CanRefillAt(c) {
				take(c)
			}
		}
	}
	return best, found
}

func TestMMORefillPositionExactParity(t *testing.T) {
	s := r.New()
	s.Can = 1
	before, _ := json.Marshal(s)
	// Sweep sub-tile positions near actual wells and shoreline, including
	// the 25px + 76px reach boundaries and invalid out-of-map feet.
	for _, o := range s.Objects {
		if o.Kind == r.Well {
			for dx := -30; dx <= 30; dx++ {
				for dy := -30; dy <= 30; dy += 3 {
					p := o.Door().Center().Add(world.Vec{X: float64(dx), Y: float64(dy)})
					v := mmoFarmActionView{state: s, position: p}
					a, ok := mmoRefillTarget(v)
					b, want := legacyMMORefillPosition(v)
					if a != b || ok != want {
						t.Fatalf("well %v", p)
					}
				}
			}
		}
	}
	for row := -1; row <= r.Rows; row += 3 {
		for col := -1; col <= r.Cols; col += 3 {
			for _, off := range []world.Vec{{}, {X: 7, Y: -7}} {
				v := mmoFarmActionView{state: s, position: r.At(row, col).Center().Add(off)}
				a, ok := mmoRefillTarget(v)
				b, want := legacyMMORefillPosition(v)
				if a != b || ok != want {
					t.Fatalf("shore %v", v.position)
				}
			}
		}
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("authority state mutated")
	}
}
func BenchmarkMMORefillExplicitFeet(b *testing.B) {
	s := r.New()
	s.Can = 1
	v := mmoFarmActionView{state: s, position: s.Player}
	for _, o := range s.Objects {
		if o.Kind == r.Well {
			v.position = o.Door().Center()
			break
		}
	}
	for _, tc := range []struct {
		name string
		fn   func(mmoFarmActionView) (r.Cell, bool)
	}{{"copy-state", legacyMMORefillPosition}, {"explicit-feet", mmoRefillTarget}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				_, _ = tc.fn(v)
			}
		})
	}
}
