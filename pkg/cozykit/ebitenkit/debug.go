package ebitenkit

import (
	"image"
	"image/color"
	"strconv"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// Debug lấy mẫu theo chu kỳ để tránh định dạng chữ mỗi lần vẽ.
type Debug struct {
	Enabled   bool
	label     string
	remaining int
}

func (d *Debug) Tick(visible int) {
	d.sample(visible, ebiten.ActualFPS, ebiten.ActualTPS)
}

func (d *Debug) sample(visible int, fps, tps func() float64) {
	if !d.Enabled {
		d.remaining = 0
		return
	}
	if d.remaining > 0 {
		d.remaining--
		return
	}
	d.label = "FPS " + strconv.Itoa(int(fps())) + "  TPS " + strconv.Itoa(int(tps())) + "  visible " + strconv.Itoa(visible)
	d.remaining = 29
}

// Draw nhận các vùng theo pixel màn hình logic.
func (d *Debug) Draw(dst *ebiten.Image, printLabel func(*ebiten.Image, string), rects ...image.Rectangle) {
	if !d.Enabled {
		return
	}
	for _, r := range rects {
		vector.StrokeRect(dst, float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()), 1, color.White, false)
	}
	if printLabel != nil {
		printLabel(dst, d.label)
	}
}
