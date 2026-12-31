package ebitenkit

import (
	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/mathx"
	"github.com/hajimehoshi/ebiten/v2"
)

// Tween chuyển từ From đến To theo tick. Thời lượng không dương tới đích ngay.
type Tween struct {
	From, To geometry.Vec2
	Ticks    int
}

func (t Tween) At(tick int) geometry.Vec2 {
	if t.Ticks <= 0 || tick >= t.Ticks {
		return t.To
	}
	k := mathx.SmoothStep(float64(tick) / float64(t.Ticks))
	return t.From.Add(t.To.Sub(t.From).Scale(k))
}

type particle struct {
	Sprite Sprite
	Path   Tween
	age    int
}

// Particles giữ thứ tự vẽ, bỏ hạt mới khi đầy.
type Particles struct{ active []particle }

func NewParticles(capacity int) *Particles { return &Particles{make([]particle, 0, max(0, capacity))} }

func (p *Particles) Emit(s Sprite, path Tween) bool {
	if len(p.active) == cap(p.active) || path.Ticks <= 0 {
		return false
	}
	p.active = append(p.active, particle{Sprite: s, Path: path})
	return true
}

func (p *Particles) Tick() {
	live := p.active[:0]
	for _, v := range p.active {
		v.age++
		if v.age < v.Path.Ticks {
			live = append(live, v)
		}
	}
	clear(p.active[len(live):])
	p.active = live
}

func (v particle) sample() Sprite {
	s := v.Sprite
	s.Position = v.Path.At(v.age)
	s.Color.ScaleAlpha(1 - float32(v.age)/float32(v.Path.Ticks))
	return s
}

func (p *Particles) Draw(dst *ebiten.Image, c camera.Transform) {
	for _, v := range p.active {
		s := v.sample()
		s.Draw(dst, c)
	}
}
