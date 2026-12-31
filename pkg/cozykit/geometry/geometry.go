// Package geometry tính vị trí và khoảng cách trên mặt phẳng.
package geometry

// Vec2 biểu diễn điểm hoặc độ dời bằng hai tọa độ cùng đơn vị.
type Vec2 struct{ X, Y float64 }

// Add cộng độ dời b vào a.
func (a Vec2) Add(b Vec2) Vec2 { return Vec2{a.X + b.X, a.Y + b.Y} }

// Sub trả về độ dời từ b đến a.
func (a Vec2) Sub(b Vec2) Vec2 { return Vec2{a.X - b.X, a.Y - b.Y} }

// Scale nhân từng thành phần với hệ số s.
func (a Vec2) Scale(s float64) Vec2 { return Vec2{a.X * s, a.Y * s} }

// DistanceSquared trả về bình phương khoảng cách, tránh lấy căn khi chỉ cần so sánh.
func DistanceSquared(a, b Vec2) float64 { d := a.Sub(b); return d.X*d.X + d.Y*d.Y }

// InRange tính cả điểm trên biên. Bán kính âm luôn trả về false.
// Dùng tọa độ hữu hạn có bình phương biểu diễn được bằng float64.
func InRange(a, b Vec2, radius float64) bool {
	return radius >= 0 && DistanceSquared(a, b) <= radius*radius
}
