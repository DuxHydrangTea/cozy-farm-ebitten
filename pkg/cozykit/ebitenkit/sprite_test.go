package ebitenkit

import (
	"math"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"github.com/hajimehoshi/ebiten/v2"
)

func TestPivot(t *testing.T) {
	c := camera.Transform{Zoom: 2, Target: geometry.Vec2{X: 1}, Offset: geometry.Vec2{Y: 7}}
	s := Sprite{Position: geometry.Vec2{X: 6, Y: 1}, Origin: geometry.Vec2{X: 2, Y: 3}, Angle: math.Pi / 2, Scale: 2}
	var op ebiten.DrawImageOptions
	s.Options(c, &op)
	x, y := op.GeoM.Apply(2, 3)
	if geometry.DistanceSquared(c.World(geometry.Vec2{X: x, Y: y}), s.Position) > 1e-16 {
		t.Fatal(x, y)
	}
	x, y = op.GeoM.Apply(3, 3)
	if math.Abs(x-10)+math.Abs(y-13) > 1e-8 {
		t.Fatal(x, y)
	}
}

func BenchmarkE03(b *testing.B) {
	s := Sprite{Position: geometry.Vec2{X: 11, Y: 22}, Origin: geometry.Vec2{X: 4, Y: 8}}
	c := camera.Transform{Zoom: 2}
	b.Run("native", func(b *testing.B) {
		for b.Loop() {
			var op ebiten.DrawImageOptions
			op.GeoM.Translate(-s.Origin.X, -s.Origin.Y)
			op.GeoM.Scale(c.Zoom, c.Zoom)
			p := c.Screen(s.Position)
			op.GeoM.Translate(p.X, p.Y)
		}
	})
	b.Run("kit", func(b *testing.B) {
		for b.Loop() {
			var op ebiten.DrawImageOptions
			s.Options(c, &op)
		}
	})
}
