package desktop

import (
	"image"

	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// F8 is rendered at 2x world scale, including when the final window scales
// down to 960x600. A tile-aligned apron avoids rebuilding geometry for every
// camera pixel. Only one fixed-size GPU overlay is retained per River game.
type shoreCollisionCache struct {
	img      *e.Image
	bounds   image.Rectangle // native WORLD pixels, half-open
	registry *c.Registry
	town     bool
}

func shoreVisibleBounds(cam riverCamera, window image.Point) image.Rectangle {
	return image.Rect(cam.x/2, cam.y/2, (cam.x+window.X+1)/2, (cam.y+window.Y+1)/2)
}
func shoreOverlayBounds(view image.Rectangle) image.Rectangle {
	const pad = 2 * r.Tile
	minX := view.Min.X/r.Tile*r.Tile - pad
	minY := view.Min.Y/r.Tile*r.Tile - pad
	// Fixed texture dimensions for both even and odd camera origins.
	width := (view.Dx()+r.Tile-2)/r.Tile*r.Tile + 2*pad + r.Tile
	height := (view.Dy()+r.Tile-2)/r.Tile*r.Tile + 2*pad + r.Tile
	return image.Rect(minX, minY, minX+width, minY+height)
}
func shoreToLayer(p image.Point, area image.Rectangle) (float32, float32) {
	return float32(2 * (p.X - area.Min.X)), float32(2 * (p.Y - area.Min.Y))
}
func (g *riverGame) drawRiverShoreCollision(dst *e.Image, cam riverCamera) {
	g.drawZoneShoreCollision(dst, cam, false)
}
func (g *riverGame) drawZoneShoreCollision(dst *e.Image, cam riverCamera, town bool) {
	view := shoreVisibleBounds(cam, dst.Bounds().Size())
	layer := &g.shoreDebug
	reg := c.Active()
	if layer.img == nil || layer.registry != reg || layer.town != town || !view.In(layer.bounds) {
		bounds := shoreOverlayBounds(view)
		size := bounds.Size().Mul(2)
		if layer.img == nil || layer.img.Bounds().Size() != size {
			if layer.img != nil {
				layer.img.Deallocate()
			}
			layer.img = e.NewImage(size.X, size.Y)
		} else {
			layer.img.Clear()
		}
		layer.bounds, layer.registry, layer.town = bounds, reg, town
		layer.paint(bounds)
	}
	var op e.DrawImageOptions
	op.GeoM.Translate(float64(2*layer.bounds.Min.X-cam.x), float64(2*layer.bounds.Min.Y-cam.y))
	dst.DrawImage(layer.img, &op)
}
func (cache *shoreCollisionCache) paint(area image.Rectangle) {
	// Convex faces share edges. Fill the whole union ONCE, without strokes, so
	// adjacent water triangles, whole tiles and waterfall interiors have no seam.
	var water vector.Path
	haveFaces := false
	cols, rows := r.Cols, r.Rows
	faces, segments := r.ShoreFaces, r.ShoreSegments
	if cache.town {
		cols, rows = r.TownDimensions()
		faces, segments = r.TownShoreFaces, r.TownShoreSegments
	}
	mapArea := area.Intersect(image.Rect(0, 0, cols*r.Tile, rows*r.Tile))
	for row := mapArea.Min.Y / r.Tile; row*r.Tile < mapArea.Max.Y; row++ {
		for col := mapArea.Min.X / r.Tile; col*r.Tile < mapArea.Max.X; col++ {
			faces(r.At(row, col), func(face r.ShoreFace) bool {
				if face.N < 3 {
					return true
				}
				haveFaces = true
				x, y := shoreToLayer(face.Points[0], area)
				water.MoveTo(x, y)
				for _, p := range face.Points[1:face.N] {
					x, y = shoreToLayer(p, area)
					water.LineTo(x, y)
				}
				water.Close()
				return true
			})
		}
	}
	if haveFaces {
		var tint vector.DrawPathOptions
		tint.ColorScale.ScaleWithColor(rgb{7, 25, 42, 48})
		vector.FillPath(cache.img, &water, nil, &tint)
	}
	// Stroke only analytical exposed world edges, not every cell/face or the
	// pixel-art alpha contour. Round caps close shared endpoints without
	// extending collision; antialiasing affects color coverage only.
	var edges vector.Path
	haveEdges := false
	segments(area.Inset(-1), func(a, b image.Point) bool {
		if a == b {
			return true
		}
		haveEdges = true
		x, y := shoreToLayer(a, area)
		edges.MoveTo(x, y)
		x, y = shoreToLayer(b, area)
		edges.LineTo(x, y)
		return true
	})
	if haveEdges {
		var ink vector.DrawPathOptions
		ink.AntiAlias = true
		ink.ColorScale.ScaleWithColor(collisionWaterInk)
		vector.StrokePath(cache.img, &edges, &vector.StrokeOptions{Width: 2, LineCap: vector.LineCapRound, LineJoin: vector.LineJoinRound}, &ink)
	}
}
