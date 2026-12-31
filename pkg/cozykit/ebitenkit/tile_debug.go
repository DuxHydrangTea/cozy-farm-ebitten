package ebitenkit

import (
	"image"
	"image/color"
	"strconv"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/grid"
	"cozyfarm.local/golang/pkg/cozykit/tilemap"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// CellInfo phản ánh đúng một lớp. Rebuilt ghi nhận lần Draw gần nhất.
type CellInfo struct {
	ID             tilemap.ID
	Mask           uint8
	Solid          bool
	Chunk          image.Point
	Dirty, Rebuilt bool
}

// Inspect không dựng ảnh hoặc cập nhật bộ nhớ đệm.
func (c *Chunks) Inspect(layer string, p image.Point) (CellInfo, bool) {
	l := c.world.Layer(layer)
	if l == nil || !p.In(c.world.Bounds()) {
		return CellInfo{}, false
	}
	k := c.world.Chunk(p)
	v := c.cache[chunkKey{l, k}]
	id := l.At(p)
	return CellInfo{ID: id, Mask: l.Mask(p), Solid: c.world.Set().Solid(id), Chunk: k,
		Dirty: v == nil || v.version != l.Version(k), Rebuilt: v != nil && v.rebuilt}, true
}

type TileDebug struct {
	Grid, Collision, Chunks, IDs, Masks bool
	// Label nhận tọa độ màn hình, ví dụ ebitenutil.DebugPrintAt.
	Label func(*ebiten.Image, string, int, int)
}

// DrawDebug vẽ lên trên bản đồ. Viền khối đỏ khi cần dựng, vàng khi vừa dựng,
// xanh khi tái sử dụng. Vùng đỏ mờ là ô đặc của lớp đang chọn.
func (c *Chunks) DrawDebug(dst *ebiten.Image, cam camera.Transform, view image.Rectangle, layer string, d TileDebug) {
	m := c.world
	if cam.Zoom <= 0 || m.Layer(layer) == nil || !(d.Grid || d.Collision || d.Chunks || d.IDs || d.Masks) {
		return
	}
	area := Tiles{Cells: m.Bounds(), Size: grid.Square(m.Size())}.Region(view)
	size := float32(float64(m.Size()) * cam.Zoom)
	project := func(p image.Point) geometry.Vec2 {
		p = p.Mul(m.Size())
		return cam.Screen(geometry.Vec2{X: float64(p.X), Y: float64(p.Y)})
	}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			p := image.Pt(x, y)
			v, _ := c.Inspect(layer, p)
			pos := project(p)
			sx, sy := float32(pos.X), float32(pos.Y)
			if d.Collision && v.Solid {
				vector.FillRect(dst, sx, sy, size, size, color.NRGBA{R: 255, A: 90}, false)
			}
			if d.Grid {
				vector.StrokeRect(dst, sx, sy, size, size, 1, color.NRGBA{R: 255, G: 255, B: 255, A: 100}, false)
			}
			if d.Chunks {
				r := m.ChunkBounds(v.Chunk)
				if p == r.Intersect(area).Min {
					corner := project(r.Min)
					ink := color.RGBA{G: 230, B: 155, A: 255}
					if v.Dirty {
						ink = color.RGBA{R: 255, A: 255}
					} else if v.Rebuilt {
						ink = color.RGBA{R: 255, G: 210, A: 255}
					}
					vector.StrokeRect(dst, float32(corner.X), float32(corner.Y), float32(r.Dx())*size, float32(r.Dy())*size, 2, ink, false)
				}
			}
			if v.ID != 0 && d.Label != nil && (d.IDs || d.Masks) {
				text := ""
				if d.IDs {
					text = strconv.FormatUint(uint64(v.ID), 10)
				}
				if d.Masks {
					text += " #" + strconv.FormatUint(uint64(v.Mask), 16)
				}
				d.Label(dst, text, int(pos.X), int(pos.Y))
			}
		}
	}
}
