package desktop

import (
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Show the authored stand only as the player approaches it. Before receiving
// the rod only the town pond is relevant; after that wake the guide when the
// rod is equipped. The guide doesn't grant a rod or choose a cast target.
func (g *riverGame) fishingGuideSpot(view r.FishingView, rod bool) (r.FishingSpot, bool) {
	scene := g.renderState()
	if scene == nil || g.fishingOtherModal() || g.fishingModal() ||
		view.Pending != nil || view.Phase != r.FishingIdle || rod && !g.fishing.selected {
		return r.FishingSpot{}, false
	}
	const reach = 5 * r.Tile
	for _, spot := range r.FishingSpots() {
		if scene.InTown() != (spot.Site == r.FishingTown) || !rod && spot.ID != r.FishingTownPond {
			continue
		}
		if world.Dist2(scene.Player, spot.Stance.Center()) <= reach*reach {
			return spot, true
		}
	}
	return r.FishingSpot{}, false
}

func (g *riverGame) fishingGuideCaption(spot r.FishingSpot, rod bool) (message string, ready bool) {
	scene := g.renderState()
	cell := r.Locate(scene.Player)
	if cell == spot.Targets[0] {
		return "Lùi khỏi mép nước về ô viền sáng · Quay lại nhìn nước", false
	}
	if cell != spot.Stance {
		return "Đến ô viền sáng ở bờ khô · Quay mặt về phía nước", false
	}
	if at, valid := scene.FishingSpotAt(spot.Facing); !valid || at.ID != spot.ID {
		return "Chân hoặc đường câu bị chắn · Dịch nhẹ trong ô viền sáng", false
	}
	if fishingFacing(g.dir) != spot.Facing {
		return "Quay mặt về phía nước theo mũi tên", false
	}
	if rod {
		return "Đúng chỗ · Space / A / chuột để thả câu", true
	}
	return "Đúng chỗ · F nhận cần câu miễn phí", true
}

// Ground-space marker, drawn below the actor and props at native tile scale.
// Two-tone border and a direction arrow do not rely on hue, movement or sound.
func (g *riverGame) drawFishingStand(dst *e.Image, ox, oy int) {
	view, rod := g.fishingStatus()
	spot, nearby := g.fishingGuideSpot(view, rod)
	if !nearby {
		return
	}
	_, ready := g.fishingGuideCaption(spot, rod)
	x, y := float64(spot.Stance.Col*r.Tile-ox), float64(spot.Stance.Row*r.Tile-oy)
	n := float64(r.Tile)
	ink := white
	if ready {
		ink = maize
	}
	fill(dst, x+1, y+1, n-2, n-2, rgb{244, 221, 156, 84})
	border(dst, x, y, n, n, 2, bark)
	border(dst, x+1, y+1, n-2, n-2, 1, ink)
	// Direction comes from the fixed authored target, not from the current
	// facing. The arrow lies just outside the highlighted stand, on the
	// water side, without implying that the water is a standable tile.
	a, b := spot.Stance.Center(), spot.Targets[0].Center()
	ux, uy := (b.X-a.X)/n, (b.Y-a.Y)/n
	x, y = x+n/2, y+n/2
	ax, ay := x+ux*(n/2+7), y+uy*(n/2+7)
	bx, by := ax-ux*4, ay-uy*4
	for _, style := range []struct {
		w float64
		c rgb
	}{{4, bark}, {2, ink}} {
		stroke(dst, ax, ay, bx-uy*4, by+ux*4, style.w, style.c)
		stroke(dst, ax, ay, bx+uy*4, by-ux*4, style.w, style.c)
	}
}
