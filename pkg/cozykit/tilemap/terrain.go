package tilemap

import (
	"fmt"
	"image"
	"maps"
)

// Từ bit thấp tới cao, Y tăng xuống dưới.
const (
	North uint8 = 1 << iota
	East
	South
	West
	NorthEast
	SouthEast
	SouthWest
	NorthWest
)

var neighbors = [8]image.Point{{X: 0, Y: -1}, {X: 1, Y: 0}, {X: 0, Y: 1}, {X: -1, Y: 0}, {X: 1, Y: -1}, {X: 1, Y: 1}, {X: -1, Y: 1}, {X: -1, Y: -1}}

// Normalize bỏ nối chéo nếu thiếu một trong hai cạnh kề.
func Normalize(mask uint8) uint8 {
	for i, pair := range [...]uint8{North | East, East | South, South | West, West | North} {
		if mask&pair != pair {
			mask &^= NorthEast << i
		}
	}
	return mask
}

// Mask chỉ nối các ô cùng loại địa hình. Ô ngoài bản đồ là trống.
func (l *Layer) Mask(p image.Point) uint8 {
	s := l.world.set
	terrain := s.Terrain(l.At(p))
	return l.maskFor(p, terrain)
}

func (l *Layer) maskFor(p image.Point, terrain string) uint8 {
	s := l.world.set
	if terrain == "" {
		return 0
	}
	var bits uint8
	for i, d := range neighbors {
		if s.Terrain(l.At(p.Add(d))) == terrain {
			bits |= 1 << i
		}
	}
	return Normalize(bits)
}

// Rule dùng Base cho mẫu chưa có ảnh riêng. Các biến thể phải cùng loại và collision.
type Rule struct {
	Base     ID
	Variants map[uint8]ID
}

type Brush struct {
	set   *Set
	rules map[string]Rule
}

func NewBrush(s *Set, rules []Rule) (*Brush, error) {
	if s == nil {
		return nil, fmt.Errorf("missing tileset")
	}
	b := &Brush{s, make(map[string]Rule)}
	for _, r := range rules {
		name := s.Terrain(r.Base)
		if name == "" || b.rules[name].Base != 0 {
			return nil, fmt.Errorf("invalid terrain base %d", r.Base)
		}
		for mask, id := range r.Variants {
			if Normalize(mask) != mask || s.Terrain(id) != name || s.Solid(id) != s.Solid(r.Base) {
				return nil, fmt.Errorf("invalid variant %d for %q mask %d", id, name, mask)
			}
		}
		r.Variants = maps.Clone(r.Variants)
		b.rules[name] = r
	}
	return b, nil
}

// Paint đổi loại rồi tính lại các ô thuộc vùng 3×3, kể cả loại cũ.
// Tên rỗng xóa ô. Mỗi ô được ghi tối đa một lần.
func (b *Brush) Paint(l *Layer, p image.Point, terrain string) error {
	base := b.rules[terrain].Base
	if l == nil || l.world.set != b.set || !p.In(l.world.bounds) || terrain != "" && base == 0 {
		return fmt.Errorf("invalid terrain %q at %v", terrain, p)
	}
	if base != 0 {
		base = b.resolve(l, p, terrain, base)
	}
	if err := l.Put(p, base); err != nil {
		return err
	}
	for _, d := range neighbors {
		q := p.Add(d)
		name := b.set.Terrain(l.At(q))
		if rule, ok := b.rules[name]; ok {
			if err := l.Put(q, b.resolve(l, q, name, rule.Base)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *Brush) resolve(l *Layer, p image.Point, name string, base ID) ID {
	mask := l.maskFor(p, name)
	if id := b.rules[name].Variants[mask]; id != 0 {
		return id
	}
	return base
}
