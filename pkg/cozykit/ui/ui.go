// Package ui bố trí các ô chọn bằng pixel nguyên.
package ui

import "cozyfarm.local/golang/pkg/cozykit/collision"

// Row là hàng ô đều nhau. Ô đầu bắt đầu tại (X,Y).
type Row struct{ X, Y, Width, Height, Gap, Count int }

// CenteredRow canh giữa theo chiều ngang. Phép chia làm tròn về 0.
func CenteredRow(viewWidth, y, count, width, height, gap int) Row {
	return Row{X: (viewWidth - count*width - (count-1)*gap) / 2, Y: y, Width: width, Height: height, Gap: gap, Count: count}
}

// Cell trả về vùng của ô thứ i, hoặc vùng rỗng nếu i không hợp lệ.
func (r Row) Cell(i int) collision.Rect {
	if i < 0 || i >= r.Count {
		return collision.Rect{}
	}
	return collision.Rect{X: r.X + i*(r.Width+r.Gap), Y: r.Y, W: r.Width, H: r.Height}
}

// Hit trả về chỉ số bắt đầu từ 0. Khe hở và điểm ngoài hàng trả về -1.
func (r Row) Hit(x, y int) int {
	if x < r.X || y < r.Y || y >= r.Y+r.Height || r.Width <= 0 || r.Gap < 0 {
		return -1
	}
	dx := x - r.X
	step := r.Width + r.Gap
	i := dx / step
	if i >= r.Count || dx%step >= r.Width {
		return -1
	}
	return i
}
