package desktop

import (
	"image"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Batch only adjacent draws in the original terrain traversal. In particular,
// do NOT paint a grass underlayer followed by all meadow details: a bent
// blade/flower can protrude into a later cell and must still be overpainted
// when that later cell's base is opaque.
const riverGrassBatchLimit = 1024

type riverGrassBatch struct {
	source   *e.Image
	vertices []e.Vertex
	indices  []uint16
	firstOp  e.DrawImageOptions
	disabled bool // independent native A/B witness
}

// Validate the decoded CPU texels at load, not by GPU readback. A replacement
// asset or unusual dimensions retain the existing single-tile draw.
func (b *riverGrassBatch) rememberArt(src *e.Image, im image.Image) {
	b.source = nil
	if src == nil || im == nil || src.Bounds().Size() != image.Pt(r.Tile, r.Tile) || !src.Bounds().In(im.Bounds()) {
		return
	}
	for y := src.Bounds().Min.Y; y < src.Bounds().Max.Y; y++ {
		for x := src.Bounds().Min.X; x < src.Bounds().Max.X; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a != 0xffff {
				return
			}
		}
	}
	b.source = src
}

func (b *riverGrassBatch) ready(g *riverGame, ox, oy, width, height int, inspect bool) bool {
	if inspect || b.disabled || g.treeRenderExport || len(g.s.Fields) < 64 || b.source == nil || b.source != g.art["grass"] || g.view == nil {
		return false
	}
	bounds := g.view.Bounds()
	return ox >= 0 && oy >= -riverFarmTopOverscan && width > 0 && height > 0 && width <= 640 && height <= 360 &&
		bounds.Min == (image.Point{}) && !bounds.Empty() && bounds.Dx() <= width+1 && bounds.Dy() <= height+1
}

// A present field suppresses all meadow detail, as in ground. The protected
// house and first shed are the only porch overlays, so conservatively stop a
// batch at any possible porch cell even if it happens to be blocked.
func (g *riverGame) grassBatchCell(p r.Cell) bool {
	if _, ok := g.s.Fields[p.ID()]; !ok || r.Land(p) != r.Grass {
		return false
	}
	for _, o := range g.s.Objects[:min(2, len(g.s.Objects))] {
		if p.Row == o.Door().Row && absRiver(p.Col-o.Foot.Col) <= 1 {
			return false
		}
	}
	return true
}

func (b *riverGrassBatch) appendCell(p r.Cell, x, y int) {
	// Use the same ColorScale values and original source coordinates as
	// DrawImage, including nonzero atlas-subimage origins. All four
	// vertices of each quad retain the same unquantized tint.
	op := riverMeadowDraw(p, x, y)
	if len(b.vertices) == 0 {
		b.firstOp = op
	}
	red, green, blue, alpha := op.ColorScale.R(), op.ColorScale.G(), op.ColorScale.B(), op.ColorScale.A()
	rect := b.source.Bounds()
	base := uint16(len(b.vertices))
	for j := range 4 {
		dx, dy := j%2*r.Tile, j/2*r.Tile
		b.vertices = append(b.vertices, e.Vertex{
			DstX: float32(x + dx), DstY: float32(y + dy),
			SrcX: float32(rect.Min.X + dx), SrcY: float32(rect.Min.Y + dy),
			ColorR: red, ColorG: green, ColorB: blue, ColorA: alpha,
		})
	}
	b.indices = append(b.indices, base, base+1, base+2, base+1, base+2, base+3)
}

func (b *riverGrassBatch) flush(dst *e.Image) {
	if len(b.vertices) == 0 {
		return
	}
	if len(b.vertices) == 4 {
		// A singleton is already an ordinary DrawImage. Keep its exact
		// prepared options rather than paying a mesh submission.
		dst.DrawImage(b.source, &b.firstOp)
	} else {
		dst.DrawTriangles(b.vertices, b.indices, b.source, &e.DrawTrianglesOptions{
			Filter: e.FilterNearest, Address: e.AddressUnsafe, ColorScaleMode: e.ColorScaleModePremultipliedAlpha,
		})
	}
	b.vertices = b.vertices[:0]
	b.indices = b.indices[:0]
}

// Keep exact existing order, flushing before each non-eligible cell (or
// finished run), never reorder a porch, water, wind brush, pen or rock.
// No new GPU textures, map caches, save state or invalidation hooks.
func (g *riverGame) drawRiverGroundPass(ox, oy, width, height int, inspect bool, tileTrace *riverTileSourceTrace, penRoadJoins map[r.Cell]bool) {
	b := &g.grassBatch
	useBatch := b.ready(g, ox, oy, width, height, inspect)
	if useBatch && b.vertices == nil {
		b.vertices = make([]e.Vertex, 0, 4*riverGrassBatchLimit)
		b.indices = make([]uint16, 0, 6*riverGrassBatchLimit)
	}
	for row := max(0, oy/16); row <= min(r.Rows-1, (oy+height)/16); row++ {
		for col := max(0, ox/16); col <= min(r.Cols-1, (ox+width)/16); col++ {
			p := r.At(row, col)
			x, y := col*16-ox, row*16-oy
			if useBatch && g.grassBatchCell(p) {
				b.appendCell(p, x, y)
				if len(b.vertices) == 4*riverGrassBatchLimit {
					b.flush(g.view)
				}
				continue
			}
			if useBatch {
				b.flush(g.view)
			}
			var trace *riverTileSourceTrace
			if inspect && p == g.aim {
				trace = tileTrace
			}
			g.ground(p, x, y, trace, penRoadJoins)
		}
	}
	if useBatch {
		b.flush(g.view)
	}
}
