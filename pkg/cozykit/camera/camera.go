// Package camera đổi tọa độ và theo dõi mục tiêu trong màn hình 2D.
package camera

import (
	"math"

	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/mathx"
)

// Transform chiếu Target trong thế giới tới Offset trên màn hình.
type Transform struct {
	Target, Offset geometry.Vec2
	Zoom           float64
}

// Screen đổi điểm thế giới thành pixel màn hình.
func (c Transform) Screen(p geometry.Vec2) geometry.Vec2 {
	return p.Sub(c.Target).Scale(c.Zoom).Add(c.Offset)
}

// World đổi ngược điểm màn hình. Zoom không dương trả về Target.
func (c Transform) World(p geometry.Vec2) geometry.Vec2 {
	if c.Zoom <= 0 {
		return c.Target
	}
	return p.Sub(c.Offset).Scale(1 / c.Zoom).Add(c.Target)
}

// Origin tính mép trái hoặc trên theo pixel, sau khi phóng đại.
// worldPixels và viewportPixels cùng đơn vị. Cảnh nhỏ được đặt giữa màn hình.
func Origin(centerPixels, worldPixels, viewportPixels int) int {
	extent := worldPixels - viewportPixels
	if extent <= 0 {
		return extent / 2
	}
	return max(0, min(extent, centerPixels-viewportPixels/2))
}

// PixelOffset căn khung nhìn theo pixel vật lý, không vượt biên.
// span theo đơn vị thế giới, logical và physical là hai kích thước dương
// của cùng một trục trên màn hình logic và màn hình thực.
func PixelOffset(center, span, zoom, logical, physical float64) float64 {
	s := physical / logical
	last := max(0, math.Floor((span*zoom-logical)*s))
	return center*zoom - mathx.Clamp(math.Round((center*zoom-logical/2)*s), 0, last)/s
}

// Follow làm mượt khi mục tiêu di chuyển từ from tới to trong seconds.
// Rate là tốc độ suy giảm mỗi giây. Snap là sai số được bỏ qua khi dừng.
type Follow struct{ Rate, Snap float64 }

// Track tính tâm mới. Khi đổi cảnh, đặt lại tâm tại đích trước khi theo dõi.
func (f Follow) Track(center, from, to geometry.Vec2, seconds float64) geometry.Vec2 {
	if !(seconds > 0 && f.Rate > 0) {
		return center
	}
	k := seconds * f.Rate
	a := -math.Expm1(-k)
	// Khi k rất nhỏ, phép trừ 1 - a/k làm mất các chữ số có nghĩa.
	var b float64
	if k <= 1e-4 {
		b = k*0.5 - k*k/6
	} else {
		b = 1 - a/k
	}
	p := center.Add(from.Sub(center).Scale(a)).Add(to.Sub(from).Scale(b))
	if from.X == to.X && math.Abs(p.X-to.X) <= f.Snap {
		p.X = to.X
	}
	if from.Y == to.Y && math.Abs(p.Y-to.Y) <= f.Snap {
		p.Y = to.Y
	}
	return p
}
