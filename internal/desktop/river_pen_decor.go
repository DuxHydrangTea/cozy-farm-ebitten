package desktop

import (
	"image"
	"os"

	"cozyfarm.local/golang/internal/landground"
	"cozyfarm.local/golang/internal/localart"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	riverPenTrough  = "pen.decor.trough"
	riverPenEggNest = "pen.decor.nest-egg"
)

// Owner-audited Nests.png frame [0,16,16,16] has alpha [0,1,16,14).
// Both nests and the trough occupy the gap between the four hen foot lanes.
var coopNestAnchors = [...]image.Point{{X: 16, Y: -35}, {X: 32, Y: -35}}
var coopTroughAnchor = image.Pt(-24, -35)
var barnTroughAnchor = image.Pt(-40, -35)

func riverPenEggNests(o r.Object) int {
	if o.Kind != r.Coop {
		return 0
	}
	n := 0
	for _, a := range o.Herd {
		n += a.Goods
	}
	return max(0, min(len(coopNestAnchors), n))
}

type penProp struct {
	kind r.Kind
	x, y int // Native-pixel contact point relative to the pen anchor.
}

var barnProps = [...]penProp{
	// Keep the right margin and the gate clear of animal feet and each other.
	{r.Barrel, 47, -34}, {r.Hay, 47, -14}, {r.Lamp, -26, 56},
}

// The small coop's trough + two nests already occupy the safe inter-lane gap.
// Additional hay/barrel art would overlap stairs, rails, or the animals.
var coopProps = [...]penProp{}

func riverPenProps(k r.Kind) []penProp {
	switch k {
	case r.Barn:
		return barnProps[:]
	case r.Coop:
		return coopProps[:]
	}
	return nil
}

// These are visual overlays only; rail and building ground shapes remain
// the sole movement blockers. Assets are never added to save data or stock.
func riverPenDirt(kind r.Kind, dr, dc int) bool {
	switch kind {
	case r.Barn:
		return dc == 0 && dr >= -3 && dr <= 1 ||
			dr == -3 && dc >= -2 && dc <= 0
	case r.Coop:
		return dc == 0 && dr >= -3 && dr <= 1 ||
			dr == -2 && dc >= 0 && dc <= 2 ||
			dr == -1 && dc == 2
	}
	return false
}

func (g *riverGame) penVisualCell(p r.Cell, owner int) bool {
	if !p.Valid() || r.Land(p) != r.Grass {
		return false
	}
	if _, field := g.s.Fields[p.ID()]; field {
		return false
	}
	i := g.s.Index(p)
	return i < 0 || i == owner
}

// All touched cells in the native destination rectangle must be safe. Use the
// full sprite rectangle (including transparent margins) for conservative
// moved-pen checks; never sample GPU alpha in Draw. Own reserved pen cells
// remain valid, but rail cells and fields/foreign objects never do.
func (g *riverGame) penVisualRect(o r.Object, owner int, q image.Rectangle) bool {
	if q.Empty() || q.Min.X < 0 || q.Min.Y < 0 || q.Max.X > r.Cols*r.Tile || q.Max.Y > r.Rows*r.Tile {
		return false
	}
	for row := q.Min.Y / r.Tile; row <= (q.Max.Y-1)/r.Tile; row++ {
		for col := q.Min.X / r.Tile; col <= (q.Max.X-1)/r.Tile; col++ {
			p := r.At(row, col)
			if !g.penVisualCell(p, owner) || r.PenRailPresent(o, p) {
				return false
			}
		}
	}
	return true
}

func penSpriteRect(at image.Point, w, h, footY int) image.Rectangle {
	return image.Rect(at.X-w/2, at.Y-footY, at.X-w/2+w, at.Y-footY+h)
}

// The verified Path_Middle is an opaque native 16px soil core. Edge-only
// autotiles can swallow the core on one-cell tracks; use the real dirt tile
// and the same stable variation policy as ordinary River roads instead.
func penDirtSource(p r.Cell) (string, image.Rectangle) {
	n := r.Hash(p.ID())
	if n%9 == 0 {
		x := int(n/9%3) * r.Tile
		return "spots", image.Rect(x, 0, x+r.Tile, r.Tile)
	}
	return "path", image.Rect(0, 0, r.Tile, r.Tile)
}

// Grass_Tiles_3's native shoulder is six grass pixels deep; its painted
// brown/dark contour starts after that shoulder. A one-cell lane has no room
// for two full shoulders. Crop away those outer six pixels on exposed axes,
// then stamp native, unscaled strips. An exposed two-axis corner uses the
// inset authored quadrant, so a dead end rounds off instead of stopping flat.
// Keep the opposite joined midpoint and never overpaint an unavailable cell.
const (
	penRimWidth = 4
	penRimInset = 6
)

type penDirtRimPart struct{ Source, Dest image.Rectangle }

func penDirtRim(joined, grass func(dc, dr int) bool) ([8]penDirtRimPart, int) {
	var out [8]penDirtRimPart
	n := 0
	exposed := func(dc, dr int) bool { return !joined(dc, dr) && grass(dc, dr) }
	quarters := landground.Neighborhood(func(dc, dr int) bool { return !exposed(dc, dr) })
	for i, src := range quarters {
		qx, qy := i%2*8, i/2*8
		dx, dy := i%2*2-1, i/2*2-1
		left, top := qx, qy
		if dx > 0 {
			left += 8 - penRimWidth
		}
		if dy > 0 {
			top += 8 - penRimWidth
		}
		xside, yside := exposed(dx, 0), exposed(0, dy)
		add := func(dst image.Rectangle, inset image.Point) {
			out[n] = penDirtRimPart{Source: dst.Sub(image.Pt(qx, qy)).Add(src.Add(inset)), Dest: dst}
			n++
		}
		switch {
		case xside && yside:
			add(image.Rect(qx, qy, qx+8, qy+8), image.Pt(-dx*penRimInset, -dy*penRimInset))
		case yside:
			add(image.Rect(qx, top, qx+8, top+penRimWidth), image.Pt(0, -dy*penRimInset))
		case xside:
			add(image.Rect(left, qy, left+penRimWidth, qy+8), image.Pt(-dx*penRimInset, 0))
		}
		// A true diagonal grass hole receives only the corresponding native
		// inside corner; don't erode a road or rail neighbor or a joined edge.
		if !xside && !yside && joined(dx, 0) && joined(0, dy) && exposed(dx, dy) {
			add(image.Rect(left, top, left+penRimWidth, top+penRimWidth), image.Point{})
		}
	}
	return out, n
}

func (g *riverGame) standardPenPathCell(o r.Object, owner int, p r.Cell) bool {
	return riverPenDirt(o.Kind, p.Row-o.Foot.Row, p.Col-o.Foot.Col) &&
		!r.PenRailPresent(o, p) && g.penVisualCell(p, owner)
}

func (g *riverGame) customPenPathCell(status r.PenRenderStatus, owner int, p r.Cell) bool {
	if !g.penVisualCell(p, owner) || g.s.Index(p) >= 0 {
		return false
	}
	for _, trough := range status.TroughCells {
		if p == trough {
			return false
		}
	}
	return true
}

func penRoadCell(p r.Cell) bool {
	return p.Valid() && r.Land(p) == r.Road
}

// The base road also needs to see a legal lane that meets it. Otherwise the
// road keeps its grass shoulder at that junction and leaves a visual gap.
func (g *riverGame) penRoadJoins(statuses map[int]r.PenRenderStatus, plans ...map[int]penPathPlan) map[r.Cell]bool {
	var joins map[r.Cell]bool
	add := func(p r.Cell) {
		if !penRoadCell(p.Add(-1, 0)) && !penRoadCell(p.Add(1, 0)) &&
			!penRoadCell(p.Add(0, -1)) && !penRoadCell(p.Add(0, 1)) {
			return
		}
		if joins == nil {
			joins = make(map[r.Cell]bool)
		}
		joins[p] = true
	}
	var network map[int]penPathPlan
	if len(plans) > 0 {
		network = plans[0]
	} else {
		network = g.penPathPlans(statuses)
	}
	for _, plan := range network {
		for _, p := range plan.order {
			add(p)
		}
	}
	return joins
}

// Exposed soil edges depend on the *underlying* grass, not on another
// tile's placement eligibility. In particular the legal lane ends before
// a trough, fence, gate, flower pot, or plot; the occupied neighbor must
// never be painted, but the last lane tile still needs a native rim.
// Only the actual north contact of the doorway lane stays flush. Standard house art is shifted four native tiles north of Foot;
// Custom house art uses Foot itself. No adjoining side or diagonal rim
// is suppressed just because it is inside the building reservation.
func penHouseThreshold(o r.Object) r.Cell {
	if o.IsCustomPen() {
		return o.Door()
	}
	return o.Door().Add(r.ObjectSpecFor(o.Kind).DrawShift[1]/r.Tile, 0)
}

func (g *riverGame) penPathGrassRim(o r.Object, owner int, lane, q r.Cell, dirt ...func(r.Cell) bool) bool {
	if !q.Valid() || r.Land(q) != r.Grass {
		return false
	}
	threshold := penHouseThreshold(o)
	if lane == threshold && q == lane.Add(-1, 0) && g.s.Index(q) == owner {
		return false
	}
	// The actual widened doorstep touches the same pen building across
	// its immediate north row. Suppress native north concave grass
	// chips only where the real building's solid footprint is present.
	// This is a ground-side contact, not a newly painted house cell.
	paired := len(dirt) > 0 && dirt[0] != nil && lane.Row == threshold.Row &&
		(lane.Col == threshold.Col || lane.Col == threshold.Col-1 || lane.Col == threshold.Col+1) &&
		dirt[0](lane) && dirt[0](threshold)
	north := q.Row == lane.Row-1 &&
		(q.Col == lane.Col || q.Col == lane.Col-1 || q.Col == lane.Col+1)
	if paired && north && g.s.Index(q) == owner && !g.s.Fits(q.Center()) {
		return false
	}
	return true
}

func (g *riverGame) drawPenDirtCell(p r.Cell, x, y int, dirt, grass func(r.Cell) bool) {
	g.drawPenDirtCellMode(p, x, y, dirt, grass, false)
}

func (g *riverGame) drawPenDirtCellMode(p r.Cell, x, y int, dirt, grass func(r.Cell) bool, wide bool, narrowAt ...func(r.Cell) bool) {
	key, src := penDirtSource(p)
	joined := func(dc, dr int) bool {
		q := p.Add(dr, dc)
		return dirt(q) || penRoadCell(q)
	}
	meadow := func(dc, dr int) bool { return grass(p.Add(dr, dc)) }
	var narrow func(dc, dr int) bool
	if wide && len(narrowAt) > 0 && narrowAt[0] != nil {
		narrow = func(dc, dr int) bool { return narrowAt[0](p.Add(dr, dc)) }
	}
	if g.penRimAtlas.grass != nil {
		variant := 0
		if key == "spots" {
			variant = 1 + src.Min.X/r.Tile
		}
		if !wide && len(narrowAt) > 0 && narrowAt[0] != nil && narrowAt[0](p) {
			g.drawRiverPenPortShade(p, x, y, joined, meadow)
		}
		g.drawComposedPenDirtCell(p, x, y, riverPenRimMask(joined, meadow, narrow, wide), variant, wide)
		return
	}
	if tile := g.art[key]; tile != nil {
		blitRiver(g.view, cutRiver(tile, src.Min.X, src.Min.Y, src.Dx(), src.Dy()), x, y, 1)
		if edge := g.art["edge"]; edge != nil {
			parts := riverPenRimParts(joined, meadow, narrow, wide)
			for _, part := range parts {
				if part.Dest.Empty() {
					continue
				}
				src, dst := part.Source, part.Dest
				blitRiver(g.view, cutRiver(edge, src.Min.X, src.Min.Y, src.Dx(), src.Dy()), x+dst.Min.X, y+dst.Min.Y, 1)
			}
		}
	}
}

func (g *riverGame) drawRiverPenGroundInView(ox, oy, width, height int, plans ...map[int]penPathPlan) {
	for i, o := range g.s.Objects {
		if !o.Kind.Pen() || o.IsCustomPen() {
			// Custom paths require the authoritative service lane from L1.
			continue
		}
		v := o.Anchor()
		if x, y := int(v.X)-ox, int(v.Y)-oy; x < -90 || x > width+90 || y < -48 || y > height+120 {
			continue
		}
		var plan penPathPlan
		if len(plans) > 0 {
			plan = plans[0][i]
		} else {
			plan = g.makePenPathPlan(o, i, r.PenRenderStatus{})
		}
		dirt := plan.dirt
		for _, p := range plan.order {
			g.drawPenDirtCellMode(p, p.Col*r.Tile-ox, p.Row*r.Tile-oy, dirt, func(q r.Cell) bool {
				return g.penPathGrassRim(o, i, p, q, plan.dirt)
			}, plan.wide[p], plan.narrow)
		}

		// Low plants are ground detail just like the farm's existing meadow.
		// Keep authored flowers outside the pen and away from the gate.
		cells, key := [...]r.Cell{o.Foot.Add(-1, -3), o.Foot.Add(-2, 3), o.Foot.Add(-3, 2)}, "tuft"
		if o.Kind == r.Coop {
			cells, key = [...]r.Cell{o.Foot.Add(1, -2), o.Foot.Add(1, 2), o.Foot.Add(-1, 4)}, "daisy"
		}
		for j, p := range cells {
			if g.penVisualCell(p, i) && !r.PenRailPresent(o, p) && !dirt(p) {
				f := (g.frame/13 + 3*j) % 8
				g.meadowBrush(p, key, f*r.Tile, 0, p.Col*r.Tile-ox, p.Row*r.Tile-oy, 0, 0, key == "daisy")
			}
		}
	}
}

// Optional in slim installations. The original, verified frame comes from
// internal/penart/spec.go; the version/path and rectangle are not inferred.
func (g *riverGame) loadRiverPenDecor(root *os.Root) {
	const path = "Outdoor decoration/Water_Troughs.png"
	if sheet := localart.ReadPNG(root, path, 96, 32); sheet != nil {
		src := e.NewImageFromImage(sheet)
		g.art[riverPenTrough] = cutRiver(src, 64, 0, 32, 16)
		g.artSourcePaths[riverPenTrough] = path
	}
	// The egg frame is verified in the Odin project's farm_care_nest.odin.
	// Do not infer an empty-nest frame from the rest of the atlas.
	const nests = "Outdoor decoration/Nests.png"
	if sheet := localart.ReadPNG(root, nests, 48, 64); sheet != nil {
		src := e.NewImageFromImage(sheet)
		g.art[riverPenEggNest] = cutRiver(src, 0, 16, 16, 16)
		g.artSourcePaths[riverPenEggNest] = nests
	}
}

func (g *riverGame) queueRiverPenProps(i int, o r.Object, ox, oy int, alpha float32, lampKey string, lampLighting riverLampLighting, add func(int, func())) {
	if o.IsCustomPen() {
		// Never infer Custom prop sites from Standard offsets.
		return
	}
	v := o.Anchor()
	for _, p := range riverPenProps(o.Kind) {
		spec := r.ObjectSpecFor(p.kind)
		sprite := g.art[spec.Sprite]
		if p.kind == r.Lamp && g.art[lampKey] != nil {
			sprite = g.art[lampKey]
		}
		x, y := int(v.X)+p.x, int(v.Y)+p.y
		if sprite == nil {
			continue
		}
		dst := penSpriteRect(image.Pt(x, y), sprite.Bounds().Dx(), sprite.Bounds().Dy(), sprite.Bounds().Dy())
		if !g.penVisualRect(o, i, dst) {
			continue
		}
		add(y, func() {
			if p.kind == r.Lamp && lampKey != "lamp" && g.art[lampKey] != nil {
				lampLighting.draw(g.view, sprite, dst.Min.X-ox, dst.Min.Y-oy, alpha, true)
			} else {
				blitRiver(g.view, sprite, dst.Min.X-ox, dst.Min.Y-oy, alpha)
			}
		})
	}
	if sprite := g.art[riverPenEggNest]; sprite != nil {
		for _, nest := range coopNestAnchors[:riverPenEggNests(o)] {
			at := image.Pt(int(v.X), int(v.Y)).Add(nest)
			dst := penSpriteRect(at, 16, 16, 14)
			if g.penVisualRect(o, i, dst) {
				add(at.Y, func() {
					blitRiver(g.view, sprite, dst.Min.X-ox, dst.Min.Y-oy, alpha)
				})
			}
		}
	}
	if sprite := g.art[riverPenTrough]; sprite != nil {
		offset := barnTroughAnchor
		if o.Kind == r.Coop {
			offset = coopTroughAnchor
		}
		at := image.Pt(int(v.X), int(v.Y)).Add(offset)
		dst := penSpriteRect(at, 32, 16, 14)
		if g.penVisualRect(o, i, dst) {
			add(at.Y, func() {
				blitRiver(g.view, sprite, dst.Min.X-ox, dst.Min.Y-oy, alpha)
			})
		}
	}
}

// The service lane is authoritative layout data. Draw only the actual grass
// portion of that lane (e.g. an existing roadway is never painted over).
// A valid gate remains the normal independently placed world object.
func (g *riverGame) drawCustomPenGroundInView(statuses map[int]r.PenRenderStatus, ox, oy, width, height int, plans ...map[int]penPathPlan) {
	for i, o := range g.s.Objects {
		if !o.IsCustomPen() {
			continue
		}
		status, ok := statuses[i]
		if !ok || status.Reason != r.PenReady {
			continue
		}
		var plan penPathPlan
		if len(plans) > 0 {
			plan = plans[0][i]
		} else {
			plan = g.makePenPathPlan(o, i, status)
		}
		for _, p := range plan.order {
			x, y := p.Col*r.Tile-ox, p.Row*r.Tile-oy
			if x+r.Tile <= 0 || x >= width || y+r.Tile <= 0 || y >= height {
				continue
			}
			g.drawPenDirtCellMode(p, x, y, plan.dirt, func(q r.Cell) bool {
				return !plan.gateContact(p, q) && g.penPathGrassRim(o, i, p, q, plan.dirt)
			}, plan.wide[p], plan.narrow)
		}

	}
}

// The world reserves both horizontal cells for the real 32x16 trough and
// supplies its exact foot pivot (16,14). Reject malformed status instead of
// inventing a position or putting half of the art over an unreserved tile.
func customPenTroughRect(status r.PenRenderStatus) (image.Rectangle, bool) {
	if status.Mode != r.PenCustom || status.Reason != r.PenReady || !status.HasTrough || len(status.TroughCells) != 2 {
		return image.Rectangle{}, false
	}
	a, b := status.TroughCells[0], status.TroughCells[1]
	if !a.Valid() || !b.Valid() {
		return image.Rectangle{}, false
	}
	if a.Col > b.Col {
		a, b = b, a
	}
	if a.Row != b.Row || b.Col != a.Col+1 {
		return image.Rectangle{}, false
	}
	at := image.Pt(b.Col*r.Tile, a.Row*r.Tile+14)
	if status.TroughAnchor.X != float64(at.X) || status.TroughAnchor.Y != float64(at.Y) {
		return image.Rectangle{}, false
	}
	return penSpriteRect(at, 32, 16, 14), true
}
func (g *riverGame) queueCustomPenTrough(status r.PenRenderStatus, ox, oy, width, height int, add func(int, func())) {
	dst, ok := customPenTroughRect(status)
	sprite := g.art[riverPenTrough]
	if !ok || sprite == nil || !dst.Overlaps(image.Rect(ox, oy, ox+width, oy+height)) {
		return
	}
	add(int(status.TroughAnchor.Y), func() { blitRiver(g.view, sprite, dst.Min.X-ox, dst.Min.Y-oy, 1) })
}
