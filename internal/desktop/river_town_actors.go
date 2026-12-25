package desktop

import (
	"math"
	"sort"

	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// The street view and the full-town survey use the same authoritative feet and
// animation column, including when the player pauses on F4 mid-stride.
func townActorLayers(t *c.TownSpec, py int, f r.TownLifeFrame) []townLayer {
	if !f.Enabled {
		return townLayers(t, py)
	}
	layers := townStaticLayers(t, f.Count+1)
	for i, a := range f.Actors[:f.Count] {
		layers = append(layers, townLayer{y: int(math.Round(a.Pos.Y)), index: i, npc: true})
	}
	layers = append(layers, townLayer{y: py, player: true})
	sort.SliceStable(layers, func(i, j int) bool { return layers[i].y < layers[j].y })
	return layers
}

func (g *riverGame) townActor(dst *e.Image, t *c.TownSpec, f r.TownLifeFrame, index, ox, oy int) {
	if !f.Enabled {
		g.drawTownResident(dst, t.Residents[index], ox, oy)
		return
	}
	a := f.Actors[index]
	if a.Look != "" && g.cast.Draw(dst, a.Look, a.Motion, a.Facing, a.PoseTick, math.Round(a.Pos.X)-float64(ox), math.Round(a.Pos.Y)-float64(oy), a.Opacity) {
		return
	}
	g.actors.DrawNPCOpacity(dst, a.Skin, math.Round(a.Pos.X)-float64(ox), math.Round(a.Pos.Y)-float64(oy), 1, a.Facing, a.Moving, a.Column, a.Opacity)
}

// Keep both text and its pointer in the world window, clear of status panels,
// merchant menus and the bottom action bar. Never detach speech from an actor
// far offscreen just to display it against a screen edge.
func townBubbleBox(px, py, textWidth float64) (x, y, w float64, ok bool) {
	w = math.Min(320, math.Max(84, math.Ceil(textWidth)+26))
	y = math.Round(py) - 108
	if px < 16 || px > 1264 || y < 90 || y+43 > 620 {
		return 0, 0, 0, false
	}
	x = math.Round(math.Max(10, math.Min(1270-w, px-w/2)))
	return x, y, w, true
}

// Include the shadow and the full speech tail, not merely the text panel.
func townBubbleOverlaps(x, y, w float64, avoid box) bool {
	return x < float64(avoid.x+avoid.w) && x+w+2 > float64(avoid.x) &&
		y < float64(avoid.y+avoid.h) && y+40 > float64(avoid.y)
}

// Preserve the original actor-anchored speech if it is already clear. If
// fishing occupies that space, choose the nearest legal alternate location,
// preferring a short lift over detaching the tail sideways. The center lane
// avoids the town's side controls and the bottom fishing timing strip.
func townFishingBubbleBox(px, py, textWidth float64, avoid box, active bool) (x, y, w float64, ok bool) {
	x, y, w, ok = townBubbleBox(px, py, textWidth)
	blocked := func(cx, cy float64) bool {
		return townBubbleOverlaps(cx, cy, w, avoid) || townBubbleOverlaps(cx, cy, w, fishReelHUD)
	}
	if !ok || !active || !blocked(x, y) {
		return
	}
	const left, right, top = 300., 970., 90.
	bottom := float64(fishReelHUD.y)
	x0, y0 := x, y
	best := math.Inf(1)
	for _, candidate := range [][2]float64{
		{x0, float64(avoid.y) - 44},
		{float64(avoid.x) - w - 6, y0},
		{float64(avoid.x+avoid.w) + 4, y0},
		{x0, float64(avoid.y+avoid.h) + 4},
	} {
		cx := math.Round(max(left, min(right-w-2, candidate[0])))
		cy := math.Round(max(top, min(bottom-40, candidate[1])))
		if blocked(cx, cy) {
			continue
		}
		distance := math.Abs(cx-x0) + math.Abs(cy-y0)
		if cy > y0 { // retain downward-facing speech tail whenever possible
			distance += 60
		}
		if distance < best {
			x, y, best = cx, cy, distance
		}
	}
	return x, y, w, !math.IsInf(best, 1)
}

func (g *riverGame) drawTownChatter(dst *e.Image, cam riverCamera, f r.TownLifeFrame) {
	avoid, fishing := g.fishingVisualBounds(cam)
	for _, a := range f.Actors[:f.Count] {
		if a.Line == "" {
			continue
		}
		px, py := 2*math.Round(a.Pos.X)-float64(cam.x), 2*math.Round(a.Pos.Y)-float64(cam.y)
		x, y, w, ok := townFishingBubbleBox(px, py, g.ui.measure(a.Line, 17), avoid, fishing)
		if !ok {
			return
		}
		fill(dst, x+2, y+3, w, 35, rgb{24, 40, 33, 126})
		fill(dst, x, y, w, 35, rgb{49, 65, 54, 255})
		fill(dst, x+2, y+2, w-4, 31, rgb{250, 243, 215, 255})
		tip := math.Round(math.Max(x+8, math.Min(x+w-9, px)))
		for i := 0; i < 5; i++ {
			fill(dst, tip-5+float64(i), y+35+float64(i), float64(10-2*i), 1, rgb{49, 65, 54, 255})
		}
		g.ui.fitLabel(dst, x+12, y+5, w-24, a.Line, 17, rgb{46, 62, 50, 255})
		return
	}
}
