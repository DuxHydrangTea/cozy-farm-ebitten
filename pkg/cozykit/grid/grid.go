// Package grid đổi tọa độ giữa điểm và ô vuông, theo thứ tự hàng rồi cột.
package grid

import (
	"math"

	"cozyfarm.local/golang/pkg/cozykit/geometry"
)

// Square là kích thước cạnh ô theo đơn vị thế giới. Cạnh phải dương.
type Square int

// Locate dùng floor để các điểm ngay bên trái gốc thuộc cột -1.
// Không ép kết quả vào phạm vi bản đồ.
func (s Square) Locate(p geometry.Vec2) (row, col int) {
	return int(math.Floor(p.Y / float64(s))), int(math.Floor(p.X / float64(s)))
}

// Center trả về tâm hình học của ô, kể cả khi cạnh ô lẻ.
func (s Square) Center(row, col int) geometry.Vec2 {
	half := float64(s) / 2
	return geometry.Vec2{X: float64(col*int(s)) + half, Y: float64(row*int(s)) + half}
}
