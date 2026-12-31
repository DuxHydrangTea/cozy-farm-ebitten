// Package effects tính hiệu ứng từ màu gốc và tiến độ.
package effects

import (
	"image/color"
	"math"

	"cozyfarm.local/golang/pkg/cozykit/mathx"
)

// FadeRGB nhận ba kênh màu gốc và độ hiện trong [0,1].
// Kết quả đã nhân màu với alpha, có thể dùng thẳng với bộ vẽ.
func FadeRGB(r, g, b uint8, opacity float64) color.RGBA {
	a := mathx.Unit(opacity)
	return color.RGBA{R: uint8(math.Round(float64(r) * a)), G: uint8(math.Round(float64(g) * a)), B: uint8(math.Round(float64(b) * a)), A: uint8(math.Round(255 * a))}
}

// Slide di chuyển từ start đến end, chậm dần ở cả hai đầu.
func Slide(start, end, progress float64) float64 {
	return start + (end-start)*mathx.SmoothStep(progress)
}
