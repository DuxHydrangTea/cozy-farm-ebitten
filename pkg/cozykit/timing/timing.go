// Package timing tính thời gian từ các mốc do bên gọi cung cấp.
package timing

import (
	"time"

	"cozyfarm.local/golang/pkg/cozykit/mathx"
)

// Progress trả về tiến độ trong [0,1]. Khoảng không dương hoàn tất ngay tại start.
func Progress(start, now time.Time, duration time.Duration) float64 {
	if duration <= 0 {
		if now.Before(start) {
			return 0
		}
		return 1
	}
	return mathx.Unit(float64(now.Sub(start)) / float64(duration))
}

// CooldownUntil giới hạn thời gian chờ theo gợi ý của máy chủ.
// Nếu đã quá hạn hoặc giới hạn không dương thì có thể thử lại ngay.
func CooldownUntil(now, requested time.Time, limit time.Duration) time.Time {
	return now.Add(max(0, min(limit, requested.Sub(now))))
}
