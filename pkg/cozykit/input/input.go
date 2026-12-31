// Package input xử lý thao tác đã lấy mẫu theo tick.
package input

import "math"

// Repeat kích hoạt ở tick 1, sau đó tại first và mỗi interval tick.
// first phải lớn hơn 1. Khoảng lặp không dương sẽ tắt lặp.
func Repeat(held, first, interval int) bool {
	return held == 1 || first > 1 && interval > 0 && held >= first && (held-first)%interval == 0
}

// Octants trả về bốn cờ lên, xuống, trái, phải. Trục Y tăng xuống dưới.
// Điểm đúng biên vùng chết đứng yên. Biên hai hướng ưu tiên đường chéo.
func Octants(dx, dy, deadzone float64) (up, down, left, right bool) {
	if math.Hypot(dx, dy) <= deadzone {
		return
	}
	const threshold = math.Sqrt2 - 1
	ax, ay := math.Abs(dx), math.Abs(dy)
	return dy < 0 && ay >= ax*threshold, dy > 0 && ay >= ax*threshold, dx < 0 && ax >= ay*threshold, dx > 0 && ax >= ay*threshold
}
