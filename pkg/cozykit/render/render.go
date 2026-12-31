// Package render lọc điểm neo trước khi đưa vào hàng đợi vẽ.
package render

import "cozyfarm.local/golang/pkg/cozykit/collision"

// Margins cho phép điểm neo nằm ngoài màn hình nhưng thân sprite vẫn xuất hiện.
type Margins struct{ Left, Top, Right, Bottom int }

// Bounds trả vùng chứa cả hai biên từ -Left đến width+Right
// và từ -Top đến height+Bottom. Tính một lần trước vòng lặp vẽ.
func (m Margins) Bounds(width, height int) collision.Rect {
	return collision.Rect{X: -m.Left, Y: -m.Top, W: width + m.Left + m.Right + 1, H: height + m.Top + m.Bottom + 1}
}
