package tilemap

import (
	"fmt"
	"image"
	"slices"
)

// Map dùng tọa độ ô (X là cột, Y là hàng). Lớp đầu tiên nằm dưới cùng.
type Map struct {
	set         *Set
	bounds      image.Rectangle
	size, chunk int
	layers      []*Layer
	names       map[string]*Layer
}

type Layer struct {
	world    *Map
	name     string
	cells    map[image.Point]ID
	versions map[image.Point]uint64
}

func New(s *Set, bounds image.Rectangle, size, chunk int, names ...string) (*Map, error) {
	if s == nil || bounds.Empty() || size <= 0 || chunk <= 0 || len(names) == 0 {
		return nil, fmt.Errorf("invalid map geometry or layers")
	}
	m := &Map{set: s, bounds: bounds, size: size, chunk: chunk, names: make(map[string]*Layer)}
	for _, name := range names {
		if name == "" || m.names[name] != nil {
			return nil, fmt.Errorf("invalid layer %q", name)
		}
		l := &Layer{world: m, name: name, cells: make(map[image.Point]ID), versions: make(map[image.Point]uint64)}
		m.names[name] = l
		m.layers = append(m.layers, l)
	}
	return m, nil
}

func (m *Map) Set() *Set { return m.set }

func (m *Map) Bounds() image.Rectangle { return m.bounds }

func (m *Map) Size() int { return m.size }

func (m *Map) ChunkSize() int { return m.chunk }

func (m *Map) Layers() []*Layer { return slices.Clone(m.layers) }

func (m *Map) Layer(name string) *Layer { return m.names[name] }

func (m *Map) Solid(p image.Point) bool {
	for _, l := range m.layers {
		if m.set.Solid(l.At(p)) {
			return true
		}
	}
	return false
}

func (l *Layer) Name() string { return l.name }

func (l *Layer) At(p image.Point) ID { return l.cells[p] }

// Put ghi một ID trực tiếp, dùng 0 để xóa. Ghi cùng giá trị không tăng phiên bản.
func (l *Layer) Put(p image.Point, id ID) error {
	if !p.In(l.world.bounds) || id != 0 && l.world.set.Atlas(id) < 0 {
		return fmt.Errorf("layer %q: invalid tile %d at %v", l.name, id, p)
	}
	if l.cells[p] == id {
		return nil
	}
	if id == 0 {
		delete(l.cells, p)
	} else {
		l.cells[p] = id
	}
	l.versions[l.world.Chunk(p)]++
	return nil
}

// Chunk trả chỉ số khối so với góc trên trái của bản đồ, p phải ở trong bản đồ.
func (m *Map) Chunk(p image.Point) image.Point { return p.Sub(m.bounds.Min).Div(m.chunk) }

func (m *Map) ChunkBounds(k image.Point) image.Rectangle {
	p := m.bounds.Min.Add(k.Mul(m.chunk))
	return image.Rectangle{Min: p, Max: p.Add(image.Pt(m.chunk, m.chunk))}.Intersect(m.bounds)
}

func (l *Layer) Version(chunk image.Point) uint64 { return l.versions[chunk] }
