package river

import (
	"cozyfarm.local/golang/internal/world"
	"encoding/json"
	"testing"
)

func TestRiverSoleReachesGrassLipButCannotEnterLake(t *testing.T) {
	s := New()
	p := At(81, 158)
	if Land(p) != Water {
		t.Fatal("north lake edge moved")
	}
	start := world.Vec{X: float64(p.Col*Tile + 8), Y: float64(p.Row*Tile - 4)}
	s.Player = start
	for range Tile * 2 {
		s.Move(0, 1)
	}
	stop := s.Player
	if stop.Y <= float64(p.Row*Tile+1) || stop.Y >= float64((p.Row+1)*Tile) || !s.Fits(stop) {
		t.Fatal("sole should reach real grass rim inside the grid cell", stop, start)
	}
	if s.Fits(stop.Add(world.Vec{Y: 1})) {
		t.Fatal("did not stop at blocked art")
	}
	s.Move(0, 48)
	if s.Player != stop {
		t.Fatal("tunnelled into lake")
	}
	if s.CanCultivate(p) {
		t.Fatal("registration accidentally expanded farmable terrain")
	}
	s.Stock[Fence]++
	if why := s.Place(Object{Kind: Fence, Foot: p}, -1, false); why == "" {
		t.Fatal("building on the bank should remain forbidden")
	}
	raw, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	var old State
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	if err := old.ValidateLoaded(); err != nil || old.Player != stop {
		t.Fatal("legitimate shore position could not reload", err, stop, old.Player)
	}
	for range 12 {
		s.Move(0, -1)
	}
	if s.Player.Y >= start.Y {
		t.Fatal("could not walk back onto land")
	}
}

func TestRiverShoreBridgeAndFallsKeepExactPassages(t *testing.T) {
	s := New()
	for row := 55; row <= 57; row++ {
		a, b := At(row, 167).Center(), At(row, 173).Center()
		s.Player = a
		for range 6 * Tile {
			s.Move(1, 0)
		}
		if s.Player != b {
			t.Fatal("bridge east blocked", row, s.Player)
		}
		for range 6 * Tile {
			s.Move(-1, 0)
		}
		if s.Player != a {
			t.Fatal("bridge west blocked", row, s.Player)
		}
	}
	if s.Fits(At(2, 174).Center()) || !s.Fits(At(95, 147).Center()) {
		t.Fatal("waterfall or dock changed unexpectedly")
	}
}

func TestPreviousSweptShoreBoundsKeepNativePixelOracle(t *testing.T) {
	// Empty spatial index isolates terrain; no construction or save interaction.
	s := new(State)
	pixelFree := func(l, t, rr, bb float64) bool {
		for y := int(t); y <= int(bb); y++ {
			for x := int(l); x <= int(rr); x++ {
				p := At(y/Tile, x/Tile)
				rows := previousPixelShoreRows(p)
				if rows[y%Tile]&(1<<(x%Tile)) != 0 {
					return false
				}
			}
		}
		return true
	}
	for _, p := range []Cell{At(80, 163), At(81, 158), At(81, 163), At(84, 151), At(86, 149), At(55, 168), At(94, 147)} {
		for yy := -3; yy < 19; yy += 2 {
			for xx := -4; xx < 21; xx += 2 {
				a := world.Vec{X: float64(p.Col*Tile+xx) + .25, Y: float64(p.Row*Tile+yy) + .5}
				for _, d := range []world.Vec{{}, {X: 17}, {X: -4.75}, {Y: 9.25}, {Y: -18.5}} {
					b := a.Add(d)
					l, rr := min(a.X, b.X)-3, max(a.X, b.X)+3
					t0, bt := min(a.Y, b.Y)-2, max(a.Y, b.Y)
					if got, want := s.freeBounds(l, rr, t0, bt, pixelShoreGround), pixelFree(l, t0, rr, bt); got != want {
						t.Fatal("skipped or invented shoreline", p, a, d, got, want)
					}
				}
			}
		}
	}
}
