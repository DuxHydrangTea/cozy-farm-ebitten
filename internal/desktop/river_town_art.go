package desktop

import (
	"fmt"
	"image"
	"math"
	"sort"

	c "cozyfarm.local/golang/content/river"

	"cozyfarm.local/golang/internal/landground"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// The terrain, streets, artists' anchors and actors all use the same native
// 16px town coordinates as movement. The camera rounds once, after 2x zoom.
type townSurface uint8

const (
	townGrass townSurface = iota
	townRoad
	townPlaza
)

type townGroundCache struct {
	paints      map[string]*townFloorPaint
	labels      []string
	joins       [][]bool
	continuous  []bool
	spec        *c.TownSpec
	cells       []townSurface
	img, survey *e.Image
}

func (m *townGroundCache) surface(p r.Cell) townSurface {
	t := m.spec
	if t == nil || p.Row < 0 || p.Col < 0 || p.Row >= t.Rows || p.Col >= t.Cols {
		return townGrass
	}
	return m.cells[p.Row*t.Cols+p.Col]
}
func (m *townGroundCache) resolve(t *c.TownSpec) {
	if m.spec == t {
		return
	}
	if m.img != nil {
		m.img.Deallocate()
		m.img = nil
	}
	if m.survey != nil {
		m.survey.Deallocate()
		m.survey = nil
	}
	m.spec = t
	m.labels = []string{"grass", "road", "plaza"}
	ids := map[string]townSurface{"grass": townGrass, "road": townRoad, "plaza": townPlaza}
	for _, v := range t.FloorMaterials {
		if _, ok := ids[v.ID]; !ok {
			ids[v.ID] = townSurface(len(m.labels))
			m.labels = append(m.labels, v.ID)
		}
	}
	m.joins = make([][]bool, len(m.labels))
	for i := range m.joins {
		m.joins[i] = make([]bool, len(m.labels))
		m.joins[i][i] = true
	}
	m.continuous = make([]bool, len(m.labels))
	custom := map[string]bool{}
	for _, v := range t.FloorMaterials {
		custom[v.ID] = true
		m.continuous[ids[v.ID]] = v.ContinuousRim
		for _, other := range v.OpenTo {
			a, b := ids[v.ID], ids[other]
			m.joins[a][b] = true
			m.joins[b][a] = true
		}
	}
	if !custom["plaza"] && !custom["road"] {
		m.joins[townRoad][townPlaza] = true
		m.joins[townPlaza][townRoad] = true
	}
	m.cells = make([]townSurface, t.Rows*t.Cols)
	for row := 0; row < t.Rows; row++ {
		for col := 0; col < t.Cols; col++ {
			m.cells[row*t.Cols+col] = ids[t.GroundAt(row, col)]
		}
	}

}
func (m *townGroundCache) maskAt(p r.Cell) townFloorMask {
	return m.floorMask(p, m.surface(p), false)
}

// A walkable material join and a visible native brick trim are independent.
// Old packs continue using their declared open joins for both.
// Grass overhangs only where the adjacent surface is actually meadow. A
// different paving material and a body of water never create a grass edge.
func (m *townGroundCache) grassOverlapMaskAt(p r.Cell) (mask townFloorMask) {
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			q := p.Add(dy, dx)
			if q.Row < 0 || q.Col < 0 || q.Row >= m.spec.Rows || q.Col >= m.spec.Cols {
				// Out-of-map coordinates are not actual meadow.
				mask |= 1 << quarterIndex(dx, dy)
				continue
			}
			_, wet := m.spec.WaterMask(q.Row, q.Col)
			if wet || m.surface(q) != townGrass {
				mask |= 1 << quarterIndex(dx, dy)
			}
		}
	}
	return
}

func (m *townGroundCache) trimMaskAt(p r.Cell) townFloorMask {
	s := m.surface(p)
	return m.floorMask(p, s, m.continuous[s])
}
func (m *townGroundCache) floorMask(p r.Cell, s townSurface, sameOnly bool) (mask townFloorMask) {
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			other := m.surface(p.Add(dy, dx))
			if other == s || !sameOnly && m.joins[s][other] {
				mask |= 1 << quarterIndex(dx, dy)
			}
		}
	}
	return
}

// Pick the adjoining surface behind transparent rim pixels. The extreme
// corner meets the diagonal; when two brick islands touch at that point, the
// exposed field belongs to the adjoining cardinal cell, never to the brick.
func (m *townGroundCache) brickBacking(p r.Cell, q int) townSurface {
	dx, dy := 2*(q%2)-1, 2*(q/2)-1
	s := m.surface(p)
	a, b := m.surface(p.Add(0, dx)), m.surface(p.Add(dy, 0))
	if a == s && b == s {
		return s
	}
	if a == s {
		return b
	}
	if b == s {
		return a
	}
	if d := m.surface(p.Add(dy, dx)); d != s {
		return d
	}
	return a
}
func (g *riverGame) paintTownBrickBacking(dst *e.Image, p r.Cell, x, y int) {
	m := &g.townGround
	s := m.surface(p)
	for q := range 4 {
		other := m.brickBacking(p, q)
		if other == s || other == townGrass {
			continue
		} // meadow is already underneath
		dx, dy := 8*(q%2), 8*(q/2)
		mask := m.floorMask(p, other, false)
		paint := m.paints[m.labels[other]]
		if paint != nil && paint.mode == "brick_rim" {
			// Sample the adjoining fill; never recursively outline underneath a rim.
			blitRiver(dst, cutRiver(paint.tile(255, p.Col, p.Row), dx, dy, 8, 8), x+dx, y+dy, 1)
		} else if paint == nil && other == townPlaza {
			blitRiver(dst, cutRiver(g.art["paving"], p.Col%2*16+dx, p.Row%2*16+dy, 8, 8), x+dx, y+dy, 1)
		} else {
			pts := landground.Neighborhood(mask.has)
			if paint != nil {
				pts = cobbleQuarters(mask)
			}
			at := pts[q]
			blitRiver(dst, cutRiver(g.art["edge"], at.X, at.Y, 8, 8), x+dx, y+dy, 1)
			if paint != nil {
				blitRiver(dst, cutRiver(paint.tile(mask, p.Col, p.Row), dx, dy, 8, 8), x+dx, y+dy, 1)
			}
		}
	}
}
func townCamAxis(center float64, tiles, screen int) int {
	extent := 2*r.Tile*tiles - screen
	if extent <= 0 {
		return extent / 2
	}
	return max(0, min(extent, int(math.Round(center*2))-screen/2))
}
func (g *riverGame) townCamera() riverCamera {
	cols, rows := r.TownDimensions()
	player := g.renderState().Player
	center := player
	if g.renderView.townPosition != nil && g.renderTown() != nil {
		// Ignore the stale farm camera follow state for a temporary online
		// town render. All state-based checks still see the exact server pose.
		player = *g.renderView.townPosition
		center = player
	} else if g.follow.ready && g.follow.last == player {
		center = g.follow.center
	}
	return riverCamera{townCamAxis(center.X, cols, 1280), townCamAxis(center.Y-42, rows, 720), int(math.Round(2 * player.X)), int(math.Round(2 * player.Y))}
}
func townPt(a [2]int) r.Cell { return r.At(a[0], a[1]) }
func (g *riverGame) paintTownGround(dst *e.Image, t *c.TownSpec, p r.Cell, x, y int) {
	m := &g.townGround
	if stamp, rows := r.TownShoreArt(p); stamp != nil {
		if stamp.ID() == 255 {
			blitRiver(dst, g.art["water"], x, y, 1)
		} else {
			dry, wet := g.shoreSprites(stamp, rows)
			op := riverMeadowDraw(p, x, y)
			dst.DrawImage(dry, &op)
			blitRiver(dst, wet, x, y, 1)
		}
		return
	}
	n := int(r.Hash(p.Row*271 + p.Col))
	s := m.surface(p)
	// Meadows fade softly between authored paths; no procedural replacement
	// for the town's native tile atlas. A single grass sprite is used in both zones.
	if paint := m.paints[m.labels[s]]; paint != nil {
		mask := m.maskAt(p)
		if paint.mode == "brick_rim" {
			op := riverMeadowDraw(p, x, y)
			dst.DrawImage(g.art["grass"], &op)
			if m.continuous[s] {
				g.paintTownBrickBacking(dst, p, x, y)
				mask = m.trimMaskAt(p)
			}
		} else {
			for i, src := range cobbleQuarters(mask) {
				blitRiver(dst, cutRiver(g.art["edge"], src.X, src.Y, 8, 8), x+8*(i%2), y+8*(i/2), 1)
			}
		}
		blitRiver(dst, paint.tile(mask, p.Col, p.Row), x, y, 1)
		if paint.grass != nil {
			if lip := paint.grassTile(m.grassOverlapMaskAt(p)); lip != nil {
				blitRiver(dst, lip, x, y, 1)
			}
		}
		return
	}
	switch s {
	case townGrass:
		op := riverMeadowDraw(p, x, y)
		dst.DrawImage(g.art["grass"], &op)
		if n%23 == 0 {
			blitRiver(dst, cutRiver(g.art["flowers"], (n/11%5)*16, min(4+n/59%3, g.art["flowers"].Bounds().Dy()/16-1)*16, 16, 16), x, y, 1)
		} else if n%9 == 0 {
			blitRiver(dst, cutRiver(g.art["blades"], (n%8)*16, 0, 16, 16), x, y, 1)
		}
	case townPlaza:
		// Bond-pattern at native size. A short darker inlay demarcates the
		// square without turning the paving into a second impassable boundary.
		im := cutRiver(g.art["paving"], p.Col%2*16, p.Row%2*16, 16, 16)
		if cob := g.art["town-world-cobble"]; cob != nil && m.surface(p.Add(-2, 0)) == s && m.surface(p.Add(2, 0)) == s && m.surface(p.Add(0, -2)) == s && m.surface(p.Add(0, 2)) == s {
			im = cob
		}
		var op e.DrawImageOptions
		op.GeoM.Translate(float64(x), float64(y))
		if m.surface(p.Add(-1, 0)) != s || m.surface(p.Add(1, 0)) != s || m.surface(p.Add(0, -1)) != s || m.surface(p.Add(0, 1)) != s {
			op.ColorScale.Scale(.9, .87, .86, 1)
		}
		dst.DrawImage(im, &op)
	default:
		q := landground.Neighborhood(func(dx, dy int) bool { return m.joins[s][m.surface(p.Add(dy, dx))] })
		for i, pt := range q {
			blitRiver(dst, cutRiver(g.art["edge"], pt.X, pt.Y, 8, 8), x+8*(i%2), y+8*(i/2), 1)
		}
	}
}

// Draw the static terrain once for both the playable camera and native F4
// survey. No schematic fallback or repeated full-map draw for large towns.
func (g *riverGame) townGroundLayer(t *c.TownSpec) *e.Image {
	m := &g.townGround
	m.resolve(t)
	if m.img == nil && c.TownExtentOK(t.Rows, t.Cols) {
		m.img = e.NewImage(t.Cols*r.Tile, t.Rows*r.Tile)
		for y := 0; y < t.Rows; y++ {
			for x := 0; x < t.Cols; x++ {
				g.paintTownGround(m.img, t, r.At(y, x), x*r.Tile, y*r.Tile)
			}
		}
	}
	return m.img
}
func (g *riverGame) drawTownGround(t *c.TownSpec, ox, oy int) {
	m := &g.townGround
	g.townGroundLayer(t)
	if m.img != nil {
		blitRiver(g.view, m.img, -ox, -oy, 1)
		return
	}
	for y := max(0, oy/16); y <= min(t.Rows-1, (oy+360)/16); y++ {
		for x := max(0, ox/16); x <= min(t.Cols-1, (ox+640)/16); x++ {
			g.paintTownGround(g.view, t, r.At(y, x), x*16-ox, y*16-oy)
		}
	}
}

type townLayer struct {
	y, index                          int
	npc, player, sign, boundary, yard bool
	windLeaf, remote                  bool
}

func townLayers(t *c.TownSpec, py int) []townLayer {
	a := townStaticLayers(t, len(t.Residents)+1)
	for i, n := range t.Residents {
		a = append(a, townLayer{y: n.Cell[0]*16 + 8, index: i, npc: true})
	}
	a = append(a, townLayer{y: py, player: true})
	sort.SliceStable(a, func(i, j int) bool { return a[i].y < a[j].y })
	return a
}
func (g *riverGame) drawTownFrame(screen *e.Image) {
	g.drawTownFrameWithGarden(screen, g.gardenPhaseForDraw())
}
func (g *riverGame) drawTownFrameWithGarden(screen *e.Image, phase r.GardenPhase) {
	viewState := g.renderState()
	t := &c.Active().Town
	soil, visual := gardenVisualLayers(t, phase)
	cam := g.cameraPixels()
	ox, oy := cam.x/2, cam.y/2
	base := g.view
	// Clearing is necessary both for a smaller custom map and the first frame
	// after crossing from the larger farm. Outside the map isn't walkable.
	base.Fill(rgb{50, 75, 56, 255})
	g.drawTownGround(t, ox, oy)
	g.drawGardenGround(base, soil, ox, oy)
	t = visual
	animals := viewState.TownAnimalsAt(g.townCosmeticPoseTime())
	g.drawWaterYards(base, animals, ox, oy)
	g.drawFishingStand(base, ox, oy)
	night := float32(math.Min(1, math.Max(0, math.Cos(viewState.Hour()*math.Pi/12)*2+.25)))
	red, green, blue := riverSceneTint(night, float32(viewState.Clouds())*.18)
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.ColorScale.Scale(red, green, blue, 1)
	op.GeoM.Scale(2, 2)
	op.GeoM.Translate(-float64(cam.x%2), -float64(cam.y%2))
	lampLighting := riverLampLighting{screen: screen, scene: op, night: night, dim: float32(viewState.Clouds()) * .18}
	life := viewState.TownLifeAt(g.townPoseTime(), !g.townModalOpen() && !g.debugCollision)
	layerList := townYardLayers(townActorLayers(t, cam.py/2, life), animals)
	peers := g.mmoTownPoses()
	if len(peers) > 0 {
		layerList = mmoTownLayers(layerList, peers, ox, oy)
	}
	if g.wind.active() {
		for _, f := range t.Fixtures {
			if g.wind.reg[f.Sprite].leaf == "" {
				continue
			}
			im, shift := g.townFrame(f.Sprite)
			if im == nil {
				continue
			}
			v := townPt(f.Cell).Center()
			wx, wy := int(v.X)+shift.X-im.Bounds().Dx()/2, int(v.Y)+shift.Y+8-im.Bounds().Dy()
			if leaf, ok := g.wind.leafFor(g.townWindKey(f.Sprite, im), im, wx, wy, ox, oy); ok {
				g.wind.offer(leaf)
			}
		}
		if g.wind.n > 0 {
			for i, v := range g.wind.leaves[:g.wind.n] {
				layerList = append(layerList, townLayer{y: v.depth, index: i, windLeaf: true})
			}
			sort.SliceStable(layerList, func(i, j int) bool { return layerList[i].y < layerList[j].y })
		}
	}
	for _, l := range layerList {
		if l.remote {
			g.drawMMOTownActor(g.view, peers[l.index], ox, oy)
			continue
		}
		if l.windLeaf {
			g.drawWindLeaf(g.view, g.wind.leaves[l.index], ox, oy)
			continue
		}
		if l.yard {
			g.drawYardAnimal(g.view, animals.Poses[l.index], ox, oy)
			continue
		}
		if l.player {
			screen.DrawImage(base, &op)
			g.view = g.foreground
			g.view.Clear()
			g.playerLayer.Clear()
			face := g.townFacing()
			if !g.drawFishingPose(g.playerLayer, face) {
				g.actors.DrawPlayer(g.playerLayer, 32, 41, 1, face, g.walk, g.playerTime())
			}
			g.drawFishingLine(g.playerLayer)
			pop := op
			pop.GeoM.Reset()
			pop.GeoM.Scale(2, 2)
			pop.GeoM.Translate(float64(cam.px-cam.x-64), float64(cam.py-cam.y-82))
			rr, gg, bb := riverSceneTint(riverPlayerDarkness(night), float32(viewState.Clouds())*.18)
			pop.ColorScale.Reset()
			pop.ColorScale.Scale(rr, gg, bb, 1)
			screen.DrawImage(g.playerLayer, &pop)
			continue
		}
		if l.boundary {
			g.drawTownBoundary(g.view, t, l.index, ox, oy)
			continue
		}
		if l.sign {
			g.drawTownTravelSign(g.view, r.TownExit(), ox, oy)
			continue
		}
		if l.npc {
			g.townActor(g.view, t, life, l.index, ox, oy)
			continue
		}
		if g.drawLitTownLamp(t.Fixtures[l.index], ox, oy, lampLighting) {
			continue
		}
		g.drawGardenTownFixture(g.view, t.Fixtures[l.index], ox, oy, night, phase)
	}
	screen.DrawImage(g.view, &op)
	g.view = base
	if !g.townModalOpen() {
		g.drawMMONameplates(screen, cam, peers, life, t)
		g.drawTownLabels(screen, cam, t)
		g.drawTownChatter(screen, cam, life)
		if g.debugCollision {
			g.drawTownCollision(screen, cam)
		}
		g.drawTownWorldHUD(screen, t)
		g.drawMMOTownHUD(screen)
	}
	g.drawFishingHUD(screen)
	g.drawTownOverlay(screen)
	g.drawMMOChannelPanel(screen)
}

// Back-to-front alpha composition, shared by gameplay and the survey. Do not
// fade an entire roof when an actor enters its rectangular bounding box: the
// source PNG's actual transparent pixels and semitransparent shadows decide.
func (g *riverGame) drawTownFixture(dst *e.Image, f c.TownFixture, ox, oy int, night float32) {
	im, shift := g.townFrame(f.Sprite)
	if im == nil {
		return
	}
	if f.Sprite == "lamp" {
		if alt := g.art[riverLampArtKey(night)]; alt != nil {
			im = alt
		}
	}
	v := townPt(f.Cell).Center()
	wx, wy := int(v.X)+shift.X-im.Bounds().Dx()/2, int(v.Y)+shift.Y+8-im.Bounds().Dy()
	if dst == g.view && g.wind.active() && g.wind.reg[f.Sprite].class != "" && !townBrushFlower(f.Sprite) && g.wind.drawPlant(dst, im, g.townWindKey(f.Sprite, im), wx-ox, wy-oy, wx, wy, 1) {
		return
	}
	if townBrushFlower(f.Sprite) {
		g.nativeBrush(dst, im, f.Sprite, wx-ox, wy-oy, wx, wy, true, 1)
	} else {
		blitRiver(dst, im, wx-ox, wy-oy, 1)
	}
}

const townSignOffsetX, townSignOffsetY = 7, -12

func (g *riverGame) drawTownResident(dst *e.Image, n c.TownResident, ox, oy int) {
	scene := g.renderState()
	v := townPt(n.Cell).Center()
	facing := "south"
	if math.Abs(v.X-scene.Player.X) > math.Abs(v.Y-scene.Player.Y) && math.Abs(v.X-scene.Player.X) < 30 {
		if scene.Player.X < v.X {
			facing = "west"
		} else {
			facing = "east"
		}
	}
	g.actors.DrawNPC(dst, n.Skin, v.X-float64(ox), v.Y-float64(oy), 1, facing, false, g.frame/36%6)
}
func (g *riverGame) drawTownTravelSign(dst *e.Image, p r.Cell, ox, oy int) {
	im, shift := g.townFrame("sign")
	if im == nil {
		return
	}
	v := p.Center()
	// Signpost at the side of the entry, not on the travel position.
	blitRiver(dst, im, int(v.X)+shift.X-ox+townSignOffsetX-im.Bounds().Dx()/2, int(v.Y)+shift.Y-oy+townSignOffsetY-im.Bounds().Dy(), 1)
}
func townProject(cam riverCamera, c r.Cell) (float64, float64) {
	v := c.Center()
	return 2*v.X - float64(cam.x), 2*v.Y - float64(cam.y)
}
func (g *riverGame) drawTownCollision(dst *e.Image, cam riverCamera) {
	if len(c.Active().Town.WaterPatches) > 0 {
		g.drawZoneShoreCollision(dst, cam, true)
	}
	// Movement also clips the player's sole to the walkable scene rectangle.
	cols, rows := r.TownDimensions()
	border(dst, -float64(cam.x), -float64(cam.y), float64(2*cols*r.Tile), float64(2*rows*r.Tile), 2, collisionObjectInk)
	r.TownCollisionRects(func(q image.Rectangle) bool {
		x, y := float64(2*q.Min.X-cam.x), float64(2*q.Min.Y-cam.y)
		w, h := float64(2*q.Dx()), float64(2*q.Dy())
		fill(dst, x, y, w, h, rgb{38, 18, 9, 45})
		border(dst, x, y, w, h, 2, collisionObjectInk)
		return true
	})
	p := r.PlayerContactPoints(g.renderState().Player)
	x, y := math.Round(2*p[0].X)-float64(cam.x), math.Round(2*p[0].Y)-float64(cam.y)
	border(dst, x, y, math.Round(2*p[2].X)-float64(cam.x)-x+1, math.Round(2*p[2].Y)-float64(cam.y)-y+1, 1, collisionFeetInk)
	fill(dst, 947, 92, 305, 33, rgb{29, 49, 48, 245})
	if len(c.Active().Town.WaterPatches) > 0 {
		g.ui.fitLabel(dst, 958, 97, 284, "F8 · Cam: vật cản / Lam: nước / Vàng: chân", 15, cream)
	} else {
		g.ui.fitLabel(dst, 958, 97, 284, "F8  ·  Cam: vật cản   /   Vàng: chân", 16, cream)
	}
}
func townWorldButtons() [3]box {
	return [3]box{{28, 648, 332, 49}, {974, 648, 128, 49}, {1112, 648, 140, 49}}
}
func (g *riverGame) townBadge(dst *e.Image, x, y float64, label string, accent rgb) {
	w := min(185., g.ui.measure(label, 15)+24)
	x = math.Round(x - w/2)
	if x < 0 || x+w > 1280 || y < 82 || y > 620 {
		return
	}
	fill(dst, x+2, y+3, w, 26, rgb{22, 32, 29, 100})
	fill(dst, x, y, w, 26, rgb{38, 58, 50, 242})
	fill(dst, x, y, 4, 26, accent)
	g.ui.fitLabel(dst, x+11, y+2, w-16, label, 15, cream)
}
func (g *riverGame) drawTownLabels(dst *e.Image, cam riverCamera, t *c.TownSpec) {
	for _, f := range t.Fixtures {
		if f.Approach == nil {
			continue
		}
		im, shift := g.townFrame(f.Sprite)
		if im == nil {
			continue
		}
		x, y := townProject(cam, townPt(f.Cell))
		x += float64(2 * shift.X)
		y += float64(2 * shift.Y)
		var col rgb
		switch f.Service {
		case "seed_shop":
			col = townSeed
		case "produce_market":
			col = townSale
		case "talk", "blacksmith":
			col = maize
		default:
			continue
		}
		// Just above the roof; never cover a resident's face or the shop door.
		ly := y + 16 - 2*float64(im.Bounds().Dy()) - 30
		if ly < 89 {
			ly = y + 53
		}
		g.townBadge(dst, x, ly, f.Name, col)
	}
}

var townSeed = rgb{154, 214, 153, 255}
var townSale = rgb{255, 181, 119, 255}

func (g *riverGame) drawTownWorldHUD(dst *e.Image, t *c.TownSpec) {
	scene := g.renderState()
	const panelW = 260
	fill(dst, 28, 21, panelW, 62, rgb{36, 55, 49, 244})
	fill(dst, 28, 21, 4, 62, townSeed)
	area := "THỊ TRẤN"
	if label := t.AreaLabel(int(scene.Player.Y)/r.Tile, int(scene.Player.X)/r.Tile); label != "" {
		area += "   /   " + label
	}
	g.ui.fitLabel(dst, 45, 25, panelW-28, area, 13, townSeed)
	g.ui.fitLabel(dst, 44, 44, panelW-28, t.Name, 25, cream)
	fill(dst, 985, 21, 267, 93, rgb{36, 55, 49, 244})
	clock := fmt.Sprintf("%02d:%02d     •     %d xu", scene.Minutes/60%24, scene.Minutes%60, scene.Coins)
	if g.riverRealClockActive() {
		clock = fmt.Sprintf("%02d:%02d · giờ thực · %d xu", scene.Minutes/60%24, scene.Minutes%60, scene.Coins)
	}
	g.ui.fitLabel(dst, 998, 35, 242, clock, 21, cream)
	g.drawRiverXP(dst, riverTownXPBox)
	g.drawTownNotice(dst)
	g.drawGardenCeremonyNotice(dst)
	a := g.townActionCaption()
	active := scene.NearTravel() || scene.NearbyVenue() != "" || scene.NearbyResident() != "" || scene.NearbyResidentGreetingAt(g.townPoseTime()) != ""
	btn := townWorldButtons()
	keys := [3]string{g.riverHint("E", "X"), g.riverHint("I", "Menu"), g.riverHint("F4", "LT")}
	labels := [3]string{a, "Túi", "Bản đồ"}
	if !active {
		labels[0] = "Đến gần quầy hoặc lối về"
	}
	for i, b := range btn {
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		bg := rgb{33, 52, 46, 244}
		if b.contains(g.mouseX, g.mouseY) && (i != 0 || active) {
			bg = rgb{58, 78, 62, 252}
		}
		fill(dst, x, y, w, h, bg)
		ink := cream
		key := townSeed
		if i == 0 && !active {
			ink = rgb{208, 214, 194, 255}
			key = ink
		}
		g.ui.fitLabel(dst, x+11, y+13, 40, keys[i], 17, key)
		g.ui.fitLabel(dst, x+48, y+12, w-57, labels[i], 18, ink)
	}
	g.riverButton(dst, riverControl{rhHelp, riverMotionTownOpen, "Trợ giúp", "F1"})
	g.drawResidentTownButton(dst)
	g.drawFishingTownHUD(dst)
}
