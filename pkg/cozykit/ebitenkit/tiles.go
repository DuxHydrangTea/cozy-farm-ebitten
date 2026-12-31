package ebitenkit

import (
	"image"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/grid"
	"github.com/hajimehoshi/ebiten/v2"
)

// Tiles tham chiếu bản đồ của bên gọi. Cells tính theo ô, X là cột, Y là hàng.
// Pixel (0,0) là góc trái trên ô (0,0). Hình mỗi ô vừa đúng một ô vuông.
type Tiles struct {
	Cells image.Rectangle
	Size  grid.Square
}

// Region lấy các ô giao vùng pixel, không lấy ô chỉ chạm cạnh.
func (g Tiles) Region(area image.Rectangle) image.Rectangle {
	if area.Empty() || g.Size <= 0 {
		return image.Rectangle{}
	}
	top, left := g.Size.Locate(geometry.Vec2{X: float64(area.Min.X), Y: float64(area.Min.Y)})
	bottom, right := g.Size.Locate(geometry.Vec2{X: float64(area.Max.X - 1), Y: float64(area.Max.Y - 1)})
	return image.Rect(left, top, right+1, bottom+1).Intersect(g.Cells)
}

// Blocked chỉ xét phần trong bản đồ, dừng ngay ở ô đặc đầu tiên.
func (g Tiles) Blocked(area image.Rectangle, solid func(row, col int) bool) bool {
	r := g.Region(area)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if solid(y, x) {
				return true
			}
		}
	}
	return false
}

// Draw bỏ qua ô trống (nil). View tính theo pixel thế giới.
func (g Tiles) Draw(dst *ebiten.Image, c camera.Transform, view image.Rectangle, at func(row, col int) *ebiten.Image) {
	r := g.Region(view)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			s := Sprite{Image: at(y, x), Position: geometry.Vec2{X: float64(x * int(g.Size)), Y: float64(y * int(g.Size))}}
			s.Draw(dst, c)
		}
	}
}
