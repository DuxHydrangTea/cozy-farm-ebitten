package ebitenkit

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"
)

// Sheet cắt theo hàng. Margin áp dụng cả hai bên mỗi trục.
// Phần dư nhỏ hơn một ô không tạo thêm frame.
type Sheet struct {
	Image             *ebiten.Image
	Cell, Margin, Gap image.Point
}

func (s Sheet) Frame(index int) *ebiten.Image {
	if s.Image == nil {
		return nil
	}
	r, ok := s.region(s.Image.Bounds(), index)
	if !ok {
		return nil
	}
	return s.Image.SubImage(r).(*ebiten.Image)
}

func (s Sheet) region(bounds image.Rectangle, index int) (image.Rectangle, bool) {
	size := bounds.Size().Sub(s.Margin.Mul(2))
	step := s.Cell.Add(s.Gap)
	if index < 0 || s.Margin.X < 0 || s.Margin.Y < 0 || s.Gap.X < 0 || s.Gap.Y < 0 || s.Cell.X <= 0 || s.Cell.Y <= 0 || size.X < s.Cell.X || size.Y < s.Cell.Y {
		return image.Rectangle{}, false
	}
	cols := 1 + (size.X-s.Cell.X)/step.X
	rows := 1 + (size.Y-s.Cell.Y)/step.Y
	if index/cols >= rows {
		return image.Rectangle{}, false
	}
	p := bounds.Min.Add(s.Margin).Add(image.Pt(index%cols*step.X, index/cols*step.Y))
	return image.Rectangle{Min: p, Max: p.Add(s.Cell)}, true
}

// Clip tham chiếu các frame đã cắt khi nạp. Gọi Tick sau mỗi tick hiển thị.
// Khi không lặp, giữ hình cuối cho tới Reset.
type Clip struct {
	Frames         []*ebiten.Image
	TicksPerFrame  int
	Loop, Paused   bool
	index, elapsed int
	done           bool
}

func (c *Clip) Reset() { c.index = 0; c.elapsed = 0; c.done = false }

func (c *Clip) Done() bool { return c.done || len(c.Frames) == 0 }

func (c *Clip) Current() *ebiten.Image {
	if c.index >= len(c.Frames) {
		return nil
	}
	return c.Frames[c.index]
}

func (c *Clip) Tick() {
	if c.Paused || c.Done() {
		return
	}
	c.elapsed++
	if c.elapsed < c.TicksPerFrame {
		return
	}
	c.elapsed = 0
	if c.index+1 < len(c.Frames) {
		c.index++
	} else if c.Loop {
		c.index = 0
	} else {
		c.done = true
	}
}
