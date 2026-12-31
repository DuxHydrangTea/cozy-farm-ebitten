// Package animation tính pha hoạt ảnh theo quãng đường.
package animation

import "math"

// WalkCycle mô tả một chu kỳ bước chân. Các khoảng cách dùng cùng đơn vị.
// Speed tính theo giây, Length phải dương.
type WalkCycle struct {
	Length  float64 // Quãng đường cho một vòng.
	Epsilon float64 // Ngưỡng coi như không có dịch chuyển.
	Speed   float64 // Tốc độ dự phòng khi vẫn đi nhưng chưa có vị trí mới.
	MaxStep float64 // Giới hạn cho bước dịch chuyển đo được.
}

// Advance trả về pha mới. Bên gọi quyết định khi nào dừng và đặt lại pha.
func (c WalkCycle) Advance(phase, distance, seconds float64) float64 {
	if distance <= c.Epsilon {
		distance = c.Speed * seconds
	} else if distance > c.MaxStep {
		distance = c.MaxStep
	}
	return Wrap(phase+distance, c.Length)
}

// Wrap giữ cùng quy tắc dấu với math.Mod. Đa số khung hình chưa hết
// một vòng hoặc chỉ vừa bước sang vòng kế tiếp.
func Wrap(x, length float64) float64 {
	if x >= 0 && length > 0 {
		if x < length {
			return x
		}
		if x < 2*length {
			return x - length
		}
	}
	return math.Mod(x, length)
}
