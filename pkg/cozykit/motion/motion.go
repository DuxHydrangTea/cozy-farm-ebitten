// Package motion nội suy tọa độ theo tiến độ đã chọn.
package motion

import "cozyfarm.local/golang/pkg/cozykit/geometry"

// Lerp trả về vị trí trên đường thẳng từ a tới b. t ngoài [0,1] cho phép ngoại suy.
func Lerp(a, b geometry.Vec2, t float64) geometry.Vec2 { return a.Add(b.Sub(a).Scale(t)) }
