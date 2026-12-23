package desktop

import (
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"math"
	"testing"
)

func TestRiverCollisionMatchesIndexedMapAndGate(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverGateArt(); err != nil {
		t.Fatal(err)
	}
	s := g.s
	var gates, solids, wet, clear int
	for row := range r.Rows {
		for col := range r.Cols {
			p := r.At(row, col)
			got := riverCollisionCell(s, p)
			blocked := got > 0 || got == collisionTerrain
			if blocked == s.Walkable(p) {
				t.Fatalf("overlay differs from travel at %v", p)
			}
			switch {
			case got == collisionGate:
				gates++
				if s.Objects[s.Index(p)].Kind != r.Gate {
					t.Fatal(p)
				}
			case got > 0:
				solids++
				if i := s.Index(p); got != i+1 || !s.Objects[i].Covers(p) {
					t.Fatal(p)
				}
			case got == collisionTerrain:
				wet++
				if land := r.Land(p); land != r.Water && land != r.Falls {
					t.Fatal(p)
				}
			default:
				clear++
			}
		}
	}
	if gates < 2 || solids == 0 || wet == 0 || clear == 0 || riverCollisionCell(s, r.At(-1, 0)) != collisionOutside {
		t.Fatal(gates, solids, wet, clear)
	}
}
func TestRiverCollisionProbesRetainMovementGeometry(t *testing.T) {
	s := r.New()
	for _, o := range s.Objects[:12] {
		p := o.Foot.Center()
		for _, dx := range []float64{-14, -11.001, -11, -3.01, -3, 0, 3, 3.01, 11, 11.001, 14} {
			for _, dy := range []float64{-8, -3, 0, 3, 8, 16} {
				v := p.Add(world.Vec{X: dx, Y: dy})
				want := true
				for _, x := range []float64{-5, 5} {
					for _, y := range []float64{-5, 5} {
						want = want && s.Walkable(r.Locate(v.Add(world.Vec{X: x, Y: y})))
					}
				}
				if s.Fits(v) != want {
					t.Fatal(v)
				}
				points := r.PlayerContactPoints(v)
				for i, off := range [4]world.Vec{{X: -5, Y: -5}, {X: 5, Y: -5}, {X: 5, Y: 5}, {X: -5, Y: 5}} {
					if math.Abs(points[i].X-v.X-off.X) > 1e-8 || math.Abs(points[i].Y-v.Y-off.Y) > 1e-8 {
						t.Fatal(v, i, points)
					}
				}
			}
		}
	}
}
func TestRiverCollisionOverlayIndependentAndTransient(t *testing.T) {
	g := farmCheckGame()
	if g.riverCollisionVisible() {
		t.Fatal("visible on launch")
	}
	g.toggleRiverCollision()
	g.toggleRiverTileGrid()
	if !g.riverCollisionVisible() || !g.riverTileGridVisible() {
		t.Fatal("debug layers not independent")
	}
	for _, flag := range []*bool{&g.help, &g.mapOpen, &g.inv.open, &g.cropPicker, &g.farmPanel.open, &g.saveExit.open} {
		*flag = true
		if g.riverCollisionVisible() {
			t.Fatal("visible in menu")
		}
		*flag = false
	}
	g.toggleRiverCollision()
	if g.riverCollisionVisible() || !g.riverTileGridVisible() {
		t.Fatal("did not restore F6")
	}
}
