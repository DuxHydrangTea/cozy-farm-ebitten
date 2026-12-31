package desktop

import (
	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Renderer uses the real detached domain view. Empty is only a nil/no-feature
// presentation sentinel, not persistent state.
func (g *riverGame) gardenPhaseForDraw() r.GardenPhase {
	scene := g.renderState()
	if scene == nil {
		return ""
	}
	return scene.CommunityGardenView().Phase
}
func gardenVisualEnabled(p r.GardenPhase) bool {
	return p == r.GardenFunding || p == r.GardenConstruction || p == r.GardenCompleted
}
func gardenVisualLayers(t *c.TownSpec, phase r.GardenPhase) ([]c.TownFixture, *c.TownSpec) {
	if _, _, ok := c.CommunityGardenLandmark(t); !ok || !gardenVisualEnabled(phase) {
		return nil, t
	}
	cells := [][2]int{{1, 38}, {3, 36}}
	if phase == r.GardenConstruction || phase == r.GardenCompleted {
		cells = append(cells, [2]int{2, 37}, [2]int{2, 38}, [2]int{3, 37}, [2]int{3, 38}, [2]int{2, 40}, [2]int{2, 41})
	}
	soil := make([]c.TownFixture, len(cells))
	for i, p := range cells {
		soil[i] = c.TownFixture{Cell: p, Sprite: "town.res-soil", Service: "none"}
	}
	if phase != r.GardenCompleted {
		return soil, t
	}
	visual := *t
	visual.Fixtures = append([]c.TownFixture(nil), t.Fixtures...)
	for _, p := range []c.TownFixture{
		{Cell: [2]int{1, 38}, Sprite: "town.blue-spikes", Service: "none"},
		{Cell: [2]int{3, 36}, Sprite: "town.pink-bells", Service: "none"},
		{Cell: [2]int{2, 40}, Sprite: "town.gold-blooms", Service: "none"},
	} {
		visual.Fixtures = append(visual.Fixtures, p)
	}
	return soil, &visual
}

func (g *riverGame) drawGardenGround(dst *e.Image, soil []c.TownFixture, ox, oy int) {
	for _, f := range soil {
		g.drawTownFixture(dst, f, ox, oy, 0)
	}
}
func (g *riverGame) drawGardenTownFixture(dst *e.Image, f c.TownFixture, ox, oy int, night float32, phase r.GardenPhase) {
	if gardenVisualEnabled(phase) && f.ID == c.CommunityGardenPennantFixtureID && (phase != r.GardenCompleted || g.ui != nil && g.ui.reduced) {
		if frame, ok := g.townFrames[f.Sprite]; ok {
			p := townPt(f.Cell).Center()
			blitRiver(dst, frame.img, int(p.X)+frame.offset.X-frame.img.Bounds().Dx()/2-ox, int(p.Y)+frame.offset.Y+8-frame.img.Bounds().Dy()-oy, 1)
			return
		}
	}
	g.drawTownFixture(dst, f, ox, oy, night)
}
