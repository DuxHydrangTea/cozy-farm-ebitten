package desktop

import (
	"image"

	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

const riverPorchMaterial = "plaza"

var (
	riverPorchFill = [4]int{0, 0, 32, 32}
	riverPorchRim  = [4]int{80, 0, 32, 32}
)

func supportsRiverPorch(p rc.TownFloorMaterial) bool {
	return p.ID == riverPorchMaterial && p.Asset == "Tiles/Pavement_Tiles.png" &&
		p.Mode == "brick_rim" && p.ContinuousRim && p.Fill != nil && *p.Fill == riverPorchFill &&
		p.Outer != nil && *p.Outer == riverPorchRim
}

// The northern side meets the facade; the other sides use the same native
// quarter-tiler as town paving. A blocked side tile becomes an exposed edge.
func riverPorchMask(west, east bool) townFloorMask {
	mask := townFloorMask(1 << quarterIndex(0, -1))
	if west {
		mask |= 1<<quarterIndex(-1, -1) | 1<<quarterIndex(-1, 0)
	}
	if east {
		mask |= 1<<quarterIndex(1, -1) | 1<<quarterIndex(1, 0)
	}
	return mask
}

func (v *townFloorPaint) prepareRiverPorch() {
	v.riverPorch = true
	for i := range 4 {
		mask := riverPorchMask(i&1 != 0, i&2 != 0)
		for row := range 2 {
			for col := range 2 {
				v.tile(mask, col, row)
			}
		}
	}
}

func riverPorchCell(s *r.State, o r.Object, p r.Cell, terrain r.Terrain) bool {
	return p.Valid() && p.Row == o.Door().Row && absRiver(p.Col-o.Foot.Col) <= 1 &&
		terrain <= r.Road && s.Index(p) < 0
}

// Paint only the original three-cell doorstep of the protected house and
// first shed. This is a ground overlay; it has no footprint, route or save ID.
func (g *riverGame) drawRiverPorch(p r.Cell, terrain r.Terrain, x, y int, trace *riverTileSourceTrace) bool {
	for _, o := range g.s.Objects[:min(2, len(g.s.Objects))] {
		if !riverPorchCell(g.s, o, p, terrain) {
			continue
		}
		w, e := p.Add(0, -1), p.Add(0, 1)
		mask := riverPorchMask(riverPorchCell(g.s, o, w, r.Land(w)), riverPorchCell(g.s, o, e, r.Land(e)))
		fill := cutRiver(g.art["paving"], p.Col%2*16, p.Row%2*16, 16, 16)
		trace.record("paving", fill, true)
		if v := g.townGround.paints[riverPorchMaterial]; v != nil && v.riverPorch {
			// Only the validated authored material preloads these masks.
			// Read the tile without populating a live cache during F4/J.
			if tile := v.tiles[townFloorKey{mask, p.Col % 2, p.Row % 2}]; tile != nil {
				blitRiver(g.view, tile, x, y, 1)
				if trace != nil {
					trace.note(riverTilePart{"paving", image.Rect(80, 0, 112, 32)}, true)
				}
				return true
			}
		}
		blitRiver(g.view, fill, x, y, 1)
		return true
	}
	return false
}
