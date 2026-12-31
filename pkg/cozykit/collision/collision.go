// Package collision kiểm tra vùng chữ nhật trên lưới pixel.
package collision

// Rect có gốc ở góc trái trên. Mép phải và dưới nằm ngoài vùng.
type Rect struct{ X, Y, W, H int }

// Contains kiểm tra điểm có nằm bên trong hình chữ nhật hay không.
func (a Rect) Contains(x, y int) bool {
	return x >= a.X && x < a.X+a.W && y >= a.Y && y < a.Y+a.H
}

// OverlapArea trả diện tích giao, bằng 0 khi chỉ chạm mép.
func (a Rect) OverlapArea(b Rect) int {
	return max(0, min(a.X+a.W, b.X+b.W)-max(a.X, b.X)) * max(0, min(a.Y+a.H, b.Y+b.H)-max(a.Y, b.Y))
}
