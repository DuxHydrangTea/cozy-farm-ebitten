package ebitenkit

import (
	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"github.com/hajimehoshi/ebiten/v2"
)

// Sprite dùng Origin theo pixel tương đối trong ảnh, Position theo thế giới.
// Góc theo radian. Scale bằng 0 dùng tỉ lệ 1. Màu mặc định giữ nguyên.
type Sprite struct {
	Image            *ebiten.Image
	Position, Origin geometry.Vec2
	Scale, Angle     float64
	Color            ebiten.ColorScale
}

// Options giữ điểm neo cố định khi xoay. Camera cần Zoom dương.
func (s *Sprite) Options(c camera.Transform, op *ebiten.DrawImageOptions) {
	*op = ebiten.DrawImageOptions{ColorScale: s.Color}
	scale := s.Scale
	if scale == 0 {
		scale = 1
	}
	op.GeoM.Translate(-s.Origin.X, -s.Origin.Y)
	op.GeoM.Scale(scale*c.Zoom, scale*c.Zoom)
	if s.Angle != 0 {
		op.GeoM.Rotate(s.Angle)
	}
	p := c.Screen(s.Position)
	op.GeoM.Translate(p.X, p.Y)
}

func (s *Sprite) Draw(dst *ebiten.Image, c camera.Transform) {
	if s.Image == nil || c.Zoom <= 0 {
		return
	}
	var op ebiten.DrawImageOptions
	s.Options(c, &op)
	dst.DrawImage(s.Image, &op)
}
