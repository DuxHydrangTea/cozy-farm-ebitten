// Package tilemap quản lý bản đồ ô vuông, độc lập với engine và tài nguyên ảnh.
package tilemap

import (
	"fmt"
	"maps"
	"slices"
)

type ID uint32 // 0 là ô trống.

// Tile dùng chỉ số Atlas bắt đầu từ 0 theo hàng. Solid chặn cả ô.
type Tile struct {
	ID            ID
	Name          string
	Atlas         int
	Solid         bool
	Terrain       string
	Properties    map[string]string
	Animation     []int // Chỉ số atlas theo thứ tự phát.
	TicksPerFrame uint64
}

// Set sở hữu bản sao định nghĩa. Không thay đổi sau khi tạo.
type Set struct {
	byID  map[ID]Tile
	names map[string]ID
}

func NewSet(tiles []Tile) (*Set, error) {
	s := &Set{byID: make(map[ID]Tile), names: make(map[string]ID)}
	for _, v := range tiles {
		if v.ID == 0 || v.Name == "" || v.Atlas < 0 || s.names[v.Name] != 0 || s.byID[v.ID].ID != 0 {
			return nil, fmt.Errorf("invalid or duplicate tile %d %q", v.ID, v.Name)
		}
		v.Properties = maps.Clone(v.Properties)
		v.Animation = slices.Clone(v.Animation)
		if len(v.Animation) > 0 && (v.TicksPerFrame == 0 || slices.Min(v.Animation) < 0) {
			return nil, fmt.Errorf("invalid animation for tile %d", v.ID)
		}
		s.byID[v.ID] = v
		s.names[v.Name] = v.ID
	}
	return s, nil
}

func (s *Set) ID(name string) ID { return s.names[name] }

func (s *Set) Tile(id ID) (Tile, bool) {
	v, ok := s.byID[id]
	v.Properties = maps.Clone(v.Properties)
	v.Animation = slices.Clone(v.Animation)
	return v, ok
}

// Atlas trả -1 cho ô trống hoặc ID không tồn tại.
func (s *Set) Atlas(id ID) int {
	if t, ok := s.byID[id]; ok {
		return t.Atlas
	}
	return -1
}

func (s *Set) Solid(id ID) bool { return s.byID[id].Solid }

func (s *Set) Terrain(id ID) string { return s.byID[id].Terrain }

// Frames liệt kê chỉ số atlas cần nạp, theo thứ tự tăng dần.
func (s *Set) Frames() []int {
	var out []int
	for _, v := range s.byID {
		out = append(out, v.Atlas)
		out = append(out, v.Animation...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (s *Set) Animated(id ID) bool { return len(s.byID[id].Animation) > 0 }

// Frame dùng tick chung, không sửa trạng thái của ô hoặc làm bẩn khối.
func (s *Set) Frame(id ID, tick uint64) int {
	v, ok := s.byID[id]
	if !ok {
		return -1
	}
	if len(v.Animation) == 0 {
		return v.Atlas
	}
	return v.Animation[tick/v.TicksPerFrame%uint64(len(v.Animation))]
}
