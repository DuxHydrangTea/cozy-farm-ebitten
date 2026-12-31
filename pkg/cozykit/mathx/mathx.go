// Package mathx cung cấp phép tính vô hướng cho chuyển động và hiệu ứng.
package mathx

// Clamp giới hạn v trong đoạn đóng [lo, hi]. Cần lo <= hi.
func Clamp(v, lo, hi float64) float64 { return max(lo, min(v, hi)) }

// Unit giới hạn tiến độ trong [0,1] và giữ NaN.
func Unit(t float64) float64 { return max(0, min(1, t)) }

// SmoothStep làm dịu hai đầu của chuyển động trong khoảng [0,1].
func SmoothStep(t float64) float64 {
	t = Unit(t)
	return t * t * (3 - 2*t)
}
