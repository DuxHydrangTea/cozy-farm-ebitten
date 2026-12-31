package tilemap

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"slices"
)

// JSON là định dạng đơn giản của CozyKit. Data dùng ID theo hàng, 0 là ô trống.
// Set và quy tắc terrain được cung cấp riêng, không đọc tài nguyên từ đĩa.
type dataLayer struct {
	Name string
	Data []ID
}
type document struct {
	Width, Height, Size, Chunk int
	Layers                     []dataLayer
}

func DecodeJSON(data []byte, s *Set) (*Map, error) {
	var d document
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, err
	}
	return d.build(s)
}

func (d document) build(s *Set) (*Map, error) {
	names := make([]string, len(d.Layers))
	for i, l := range d.Layers {
		if d.Width <= 0 || d.Height <= 0 || len(l.Data)%d.Width != 0 || len(l.Data)/d.Width != d.Height {
			return nil, fmt.Errorf("bad dimensions on %q", l.Name)
		}
		names[i] = l.Name
	}
	m, err := newImported(s, d.Width, d.Height, d.Size, d.Chunk, names)
	if err != nil {
		return nil, err
	}
	for i, l := range d.Layers {
		for j, id := range l.Data {
			if id != 0 {
				if err := m.layers[i].Put(image.Pt(j%d.Width, j/d.Width), id); err != nil {
					return nil, err
				}
			}
		}
	}
	return m, nil
}

func newImported(s *Set, w, h, size, chunk int, names []string) (*Map, error) {
	if size <= 0 || w <= 0 || h <= 0 || max(w, h) > math.MaxInt/size {
		return nil, fmt.Errorf("invalid map dimensions")
	}
	return New(s, image.Rect(0, 0, w, h), size, chunk, names...)
}

type tiledLayer struct {
	Name, Type          string
	Width, Height, X, Y int
	OffsetX, OffsetY    float64
	Visible             *bool
	Opacity             *float64
	Data                []ID
}

// DecodeTiled đọc bản đồ orthogonal hữu hạn. gids ánh xạ GID gốc của Tiled
// sang ID đã khai báo. Từ chối cờ lật, layer ẩn và các layer không hỗ trợ.
func DecodeTiled(data []byte, s *Set, chunk int, gids map[uint32]ID) (*Map, error) {
	var f struct {
		Orientation                          string
		Infinite                             bool
		TileWidth, TileHeight, Width, Height int
		Layers                               []tiledLayer
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if f.Infinite || f.Orientation != "orthogonal" || f.TileWidth != f.TileHeight {
		return nil, fmt.Errorf("expected finite orthogonal square tiles")
	}
	d := document{Width: f.Width, Height: f.Height, Chunk: chunk, Size: f.TileWidth}
	for _, l := range f.Layers {
		if l.Type != "tilelayer" || l.Width != d.Width || l.Height != d.Height || l.X != 0 || l.Y != 0 || l.OffsetX != 0 || l.OffsetY != 0 || l.Visible != nil && !*l.Visible || l.Opacity != nil && *l.Opacity != 1 {
			return nil, fmt.Errorf("unsupported Tiled layer %q", l.Name)
		}
		for j, raw := range l.Data {
			if raw == 0 {
				continue
			}
			id := gids[uint32(raw)]
			if raw&0xf0000000 != 0 || id == 0 {
				return nil, fmt.Errorf("%q: unsupported GID %d", l.Name, raw)
			}
			l.Data[j] = id
		}
		d.Layers = append(d.Layers, dataLayer{l.Name, l.Data})
	}
	return d.build(s)
}

type LDKey struct{ Tileset, Tile int }
type ldTile struct {
	Px []int
	T  *int
	F  int
	A  *float64
}

type ldLayer struct {
	Name                      string   `json:"__identifier"`
	Kind                      string   `json:"__type"`
	Width                     int      `json:"__cWid"`
	Height                    int      `json:"__cHei"`
	Size                      int      `json:"__gridSize"`
	UID                       *int     `json:"__tilesetDefUid"`
	X                         int      `json:"__pxTotalOffsetX"`
	Y                         int      `json:"__pxTotalOffsetY"`
	Opacity                   *float64 `json:"__opacity"`
	Visible                   *bool
	GridTiles, AutoLayerTiles []ldTile
}

// DecodeLDtk đọc một Level JSON có layerInstances, kể cả file .ldtkl.
// Tiles và AutoLayer phải cùng lưới, mỗi vị trí tối đa một tile trong mỗi lớp.
func DecodeLDtk(data []byte, s *Set, chunk int, ids map[LDKey]ID) (*Map, error) {
	var level struct {
		LayerInstances []ldLayer
		PxWid, PxHei   int
	}
	if err := json.Unmarshal(data, &level); err != nil {
		return nil, err
	}
	layers := level.LayerInstances
	if len(layers) == 0 {
		return nil, fmt.Errorf("expected LDtk level with embedded layers")
	}
	slices.Reverse(layers)
	first := layers[0]
	names := make([]string, len(layers))
	for i, l := range layers {
		if (l.Kind != "Tiles" && l.Kind != "AutoLayer") || l.UID == nil || l.Width != first.Width || l.Height != first.Height || l.Size != first.Size || l.X != 0 || l.Y != 0 || l.Visible != nil && !*l.Visible || l.Opacity != nil && *l.Opacity != 1 {
			return nil, fmt.Errorf("unsupported LDtk layer %q", l.Name)
		}
		names[i] = l.Name
	}
	m, err := newImported(s, first.Width, first.Height, first.Size, chunk, names)
	if err != nil {
		return nil, err
	}
	if level.PxWid != first.Width*first.Size || level.PxHei != first.Height*first.Size {
		return nil, fmt.Errorf("level size mismatch")
	}
	for i, l := range layers {
		for _, v := range append(l.GridTiles, l.AutoLayerTiles...) {
			if v.F != 0 || v.A != nil && *v.A != 1 || v.T == nil || *v.T < 0 || len(v.Px) != 2 || v.Px[0]%l.Size != 0 || v.Px[1]%l.Size != 0 {
				return nil, fmt.Errorf("unsupported LDtk tile on %q", l.Name)
			}
			p := image.Pt(v.Px[0], v.Px[1]).Div(l.Size)
			id := ids[LDKey{*l.UID, *v.T}]
			if id == 0 || m.layers[i].At(p) != 0 {
				return nil, fmt.Errorf("unknown or overlapping tile at %v", p)
			}
			if err := m.layers[i].Put(p, id); err != nil {
				return nil, err
			}
		}
	}
	return m, nil
}
