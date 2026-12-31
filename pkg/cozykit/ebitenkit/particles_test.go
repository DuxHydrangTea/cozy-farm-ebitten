package ebitenkit

import (
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/geometry"
)

func TestParticles(t *testing.T) {
	p := NewParticles(2)
	path := Tween{To: geometry.Vec2{Y: 8}, Ticks: 2}
	if !p.Emit(Sprite{}, Tween{Ticks: 1}) || !p.Emit(Sprite{}, path) || p.Emit(Sprite{}, path) {
		t.Fatal("capacity")
	}
	p.Tick()
	s := p.active[0].sample()
	if s.Position.Y != 4 || s.Color.A() != 0.5 || p.active[0].Sprite.Color.A() != 1 || path.At(3).Y != 8 {
		t.Fatal(s)
	}
	p.Tick()
	if len(p.active) != 0 || !p.Emit(Sprite{}, path) {
		t.Fatal("reuse")
	}
}

func BenchmarkE09(b *testing.B) {
	p := NewParticles(64)
	for b.Loop() {
		for len(p.active) < 64 {
			p.Emit(Sprite{}, Tween{Ticks: 30})
		}
		p.Tick()
		for _, v := range p.active {
			v.sample()
		}
	}
}
