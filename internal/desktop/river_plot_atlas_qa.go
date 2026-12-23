package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

func (g *riverGame) prepareRiverSoilAtlas(scene string) error {
	s := g.s
	s.Minutes, s.Phase, s.Remaining = 12*60, 0, 200
	// A dry 3×3 neighborhood with only the selected tile watered makes
	// the two real autotiler topologies differ in the wet fixture.
	for id, f := range s.Fields {
		f.Moist = 0
		s.Fields[id] = f
	}
	focus := r.At(60, 95)
	if scene == "tile-atlas-soil-edge" {
		focus = r.At(58, 90)
		if !s.CanCultivate(focus) || s.Use(r.Hoe, focus, r.At(0, 1), 0) != 1 {
			return fmt.Errorf("river-debug: could not prepare reachable upper plot")
		}
	}
	if scene == "tile-atlas-soil-bare" {
		// Bare and non-bare are valid map entries, but only the latter
		// executes plotLayer. Neighboring skirt blits remain unreported.
		s.Fields[focus.ID()] = r.Plot{Bare: true}
	} else {
		s.SelectedCrop = r.CropWheat
		if s.Use(r.Sow, focus, r.At(0, 1), 0) != 1 {
			return fmt.Errorf("river-debug: could not sow at soil fixture")
		}
		if scene != "tile-atlas-soil-dry" && s.Use(r.Pour, focus, r.At(0, 1), 0) != 1 {
			return fmt.Errorf("river-debug: actual water action failed to add the wet layer")
		}
	}
	g.tool = r.Pour
	g.debugTileGrid = scene != "tile-atlas-soil-off"
	if scene == "tile-atlas-soil-edge" {
		return g.prepareRiverNoticeCropEdge(focus)
	}
	player := focus.Add(0, -1)
	s.Player = player.Center()
	g.follow.reset(s.Player)
	cam := g.cameraPixels()
	q := focus.Center()
	x, y := int(q.X*2)-cam.x, int(q.Y*2)-cam.y
	in := riverInput{}
	over, _ := g.routeMouse(&in, x, y, false, false, false)
	g.routeRiverAim(in, x, y, over, false, false, false)
	if err := g.stepRiver(in, x, y, false); err != nil {
		return err
	}
	if !g.pointer || g.aim != focus || !s.Fits(s.Player) {
		return fmt.Errorf("river-debug: soil fixture missed actual pointer aim %v", focus)
	}
	return nil
}
