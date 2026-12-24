package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

// Exercise mouse handoff using the real hit-test, routing, and world update on
// a throwaway debug farm. No capture, input or fixture touches the live save.
func (g *riverGame) prepareCropHoverQA(scene string) error {
	focus := r.At(59, 94)
	if err := g.prepareRiverFarmQAScene("crop-keyboard"); err != nil {
		return err
	}
	g.tool = r.Reap
	// Set a repeatable daylight row after the keyboard route's time advance.
	// These are display-only fixture states and never leave this fresh game.
	ripe, seed := r.At(59, 96), r.At(60, 95)
	g.s.Fields[focus.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: .62, Moist: 28}
	g.s.Fields[ripe.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: 1, Moist: 80}
	g.s.Fields[seed.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: 0, Moist: 100}
	switch scene {
	case "crop-hover-seed":
		focus = seed
	case "crop-hover-ripe":
		focus = ripe
	case "crop-hover-fruit":
		// 90% absolute growth is only 50% in this orchard fruit cycle.
		g.s.Fields[focus.ID()] = r.Plot{Planted: true, Crop: r.CropApple, Growth: .9, Moist: 75}
	case "crop-hover-off":
		focus = r.At(61, 94)
	}
	c := g.cameraPixels()
	x, y := focus.Col*32-c.x+16, focus.Row*32-c.y+16
	in := riverInput{}
	over, _ := g.routeMouse(&in, x, y, false, false, false)
	g.hoveredHUD = g.hitHUD(x, y)
	g.routeRiverAim(in, x, y, over, false, false, false)
	if err := g.stepRiver(in, x, y, false); err != nil {
		return err
	}
	c = g.cameraPixels()
	q, _, ok := g.cropHoverPlot(c.x, c.y)
	if !g.inspectMouse || q != focus || ok != (scene != "crop-hover-off") {
		return fmt.Errorf("crop hover: target %v, shown %t; wanted %v (%s)", q, ok, focus, scene)
	}
	return nil
}
