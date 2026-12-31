package ebitenkit

import (
	"fmt"
	"image"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/grid"
	"cozyfarm.local/golang/pkg/cozykit/tilemap"
	"github.com/hajimehoshi/ebiten/v2"
)

type chunkKey struct {
	layer *tilemap.Layer
	index image.Point
}
type movingTile struct {
	id  tilemap.ID
	pos geometry.Vec2
}
type cachedChunk struct {
	rebuilt  bool
	animated []movingTile
	version  uint64
	img      *ebiten.Image
}

// Chunks giữ ảnh theo lớp và khối trong tầm nhìn. Mỗi camera dùng một cache.
// Không thay đổi atlas khi đang dùng cache. Clear trước khi giải phóng atlas.
type Chunks struct {
	world  *tilemap.Map
	layers []*tilemap.Layer
	frames map[int]*ebiten.Image
	cache  map[chunkKey]*cachedChunk
}

// NewChunks xác thực toàn bộ atlas trước khi vẽ. Mỗi ô chiếm đúng một frame.
func NewChunks(m *tilemap.Map, s Sheet) (*Chunks, error) {
	if m == nil || s.Cell != image.Pt(m.Size(), m.Size()) || s.Image == nil {
		return nil, fmt.Errorf("map and sheet size mismatch")
	}
	c := &Chunks{world: m, layers: m.Layers(), frames: make(map[int]*ebiten.Image), cache: make(map[chunkKey]*cachedChunk)}
	for _, a := range m.Set().Frames() {
		f := s.Frame(a)
		if f == nil {
			return nil, fmt.Errorf("missing atlas frame %d", a)
		}
		c.frames[a] = f
	}
	return c, nil
}

func (c *Chunks) visible(view image.Rectangle) image.Rectangle {
	m := c.world
	cells := Tiles{Cells: m.Bounds(), Size: grid.Square(m.Size())}.Region(view)
	if cells.Empty() {
		return image.Rectangle{}
	}
	one := image.Pt(1, 1)
	return image.Rectangle{Min: m.Chunk(cells.Min), Max: m.Chunk(cells.Max.Sub(one)).Add(one)}
}

func (c *Chunks) rebuild(key chunkKey, v *cachedChunk) {
	m := c.world
	v.animated = v.animated[:0]
	area := m.ChunkBounds(key.index)
	size := m.Size()
	if v.img != nil {
		v.img.Clear()
	}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			p := image.Pt(x, y)
			id := key.layer.At(p)
			if id == 0 {
				continue
			}
			if m.Set().Animated(id) {
				v.animated = append(v.animated, movingTile{id, geometry.Vec2{X: float64(x * size), Y: float64(y * size)}})
				continue
			}
			if v.img == nil {
				v.img = ebiten.NewImage(area.Dx()*size, area.Dy()*size)
			}
			off := p.Sub(area.Min).Mul(size)
			var op ebiten.DrawImageOptions
			op.GeoM.Translate(float64(off.X), float64(off.Y))
			v.img.DrawImage(c.frames[m.Set().Atlas(id)], &op)
		}
	}
	v.version = key.layer.Version(key.index)
}

func (c *Chunks) trim(keep image.Rectangle) {
	for k, v := range c.cache {
		if !k.index.In(keep) {
			if v.img != nil {
				v.img.Deallocate()
			}
			delete(c.cache, k)
		}
	}
}

func (c *Chunks) Clear() { c.trim(image.Rectangle{}) }

func (c *Chunks) prepare(k chunkKey) (*cachedChunk, bool) {
	v := c.cache[k]
	if v != nil && v.version == k.layer.Version(k.index) {
		return v, false
	}
	if v == nil {
		v = &cachedChunk{}
		c.cache[k] = v
	}
	c.rebuild(k, v)
	return v, true
}

// Draw nhận vùng nhìn theo pixel thế giới, trả số khối vừa dựng.
// Đích vẽ cắt phần dư ở mép khối.
func (c *Chunks) Draw(dst *ebiten.Image, cam camera.Transform, view image.Rectangle, tick uint64) int {
	r := c.visible(view)
	c.trim(r)
	rebuilt := 0
	for _, l := range c.layers {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				k := chunkKey{l, image.Pt(x, y)}
				v, changed := c.prepare(k)
				v.rebuilt = changed
				if changed {
					rebuilt++
				}
				p := c.world.ChunkBounds(k.index).Min.Mul(c.world.Size())
				s := Sprite{Image: v.img, Position: geometry.Vec2{X: float64(p.X), Y: float64(p.Y)}}
				s.Draw(dst, cam)
				for _, a := range v.animated {
					s.Position = a.pos
					s.Image = c.frames[c.world.Set().Frame(a.id, tick)]
					s.Draw(dst, cam)
				}
			}
		}
	}
	return rebuilt
}
