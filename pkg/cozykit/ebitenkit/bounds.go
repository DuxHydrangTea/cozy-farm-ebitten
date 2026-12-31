// Package ebitenkit kết nối lõi CozyKit với vòng lặp Ebitengine trên client.
// Dùng các đối tượng trên luồng game, trừ khi API ghi rõ khác.
package ebitenkit

import (
	"image"

	"cozyfarm.local/golang/pkg/cozykit/collision"
)

// Bounds đổi vùng UI hoặc va chạm sang vùng cắt ảnh, không đảo chiều vùng rỗng.
func Bounds(r collision.Rect) image.Rectangle {
	return image.Rectangle{Min: image.Pt(r.X, r.Y), Max: image.Pt(r.X+r.W, r.Y+r.H)}
}
