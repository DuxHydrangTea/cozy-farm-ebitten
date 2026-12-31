// Package state ghi nhận chuyển trạng thái theo tick.
package state

// History lưu lần cập nhật và thời điểm thật sự đổi trạng thái.
// Kiểu S cần có giá trị zero hợp lệ hoặc được khởi tạo trước khi dùng.
type History[S comparable] struct {
	Current, Previous        S
	EnteredTick, UpdatedTick int
}

// Transition trả về true đúng một lần khi đổi trạng thái.
// Bên gọi kiểm tra quyền chuyển trước khi gọi hàm này.
func (h *History[S]) Transition(tick int, next S) bool {
	h.UpdatedTick = tick
	if h.Current == next {
		return false
	}
	h.Previous, h.Current = h.Current, next
	h.EnteredTick = tick
	return true
}
