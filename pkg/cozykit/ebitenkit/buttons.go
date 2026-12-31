package ebitenkit

import (
	"image"
	"image/color"

	"cozyfarm.local/golang/pkg/cozykit/ui"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// Buttons điều hướng một hàng. Focus bắt đầu ở 0. Cất trạng thái giữa các tick.
type Buttons struct {
	Row     ui.Row
	Focus   int
	capture int // chỉ số + 1, 0 là không giữ
}

// ButtonInput dùng các cạnh nhấn và nhả đã lấy mẫu, Step âm sang trái.
type ButtonInput struct {
	Cursor                          image.Point
	Press, Release, Confirm, Cancel bool
	Step                            int
}

// Update trả chỉ số được chọn hoặc -1. Cancel cũng dùng khi mất focus.
func (b *Buttons) Update(in ButtonInput) int {
	n := b.Row.Count
	if in.Cancel || n <= 0 {
		b.capture = 0
		return -1
	}
	b.Focus = max(0, min(n-1, b.Focus))
	if in.Press {
		i := b.Row.Hit(in.Cursor.X, in.Cursor.Y)
		b.capture = i + 1
		if i >= 0 {
			b.Focus = i
		}
	}
	if in.Release {
		v := b.capture
		b.capture = 0
		if v != 0 && v-1 == b.Row.Hit(in.Cursor.X, in.Cursor.Y) {
			return v - 1
		}
		return -1
	}
	if b.capture == 0 {
		b.Focus = (b.Focus + n + in.Step%n) % n
		if in.Confirm {
			return b.Focus
		}
	}
	return -1
}

// Draw vẽ nền, giao phần chữ hoặc biểu tượng cho bên gọi.
func (b *Buttons) Draw(dst *ebiten.Image, base, focus color.Color, label func(int, image.Rectangle)) {
	for i := range b.Row.Count {
		r := Bounds(b.Row.Cell(i))
		c := base
		if i == b.Focus {
			c = focus
		}
		vector.FillRect(dst, float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()), c, false)
		if label != nil {
			label(i, r)
		}
	}
}
