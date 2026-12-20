package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

// Markers use edges, not hue alone, and are rendered after the dusk overlay.
func (g *Game) contrastCues(s *ebiten.Image) {
	if !g.highContrast {
		return
	}
	p := g.camera.Screen(g.state.Player)
	z := g.camera.Zoom
	border(s, p.X-10*z, p.Y-28*z, 20*z, 30*z, 2.7*z, ink)
	border(s, p.X-10*z, p.Y-28*z, 20*z, 30*z, 1.1*z, white)
	if g.menu == focusPanel {
		return
	} // Keep the avatar, not a competing nearest-target outline.
	t := g.nearTarget()
	var at world.Vec
	size := 12.
	switch t.Kind {
	case "plot":
		at = g.state.PlotPos(t.Index)
		size = 8
	case "bed":
		at = world.BedPos
	case "gate":
		if g.state.Area == farm.Town {
			at = world.GateTown
		} else {
			at = world.GateFarm
		}
	case "processor":
		at = world.ProcessPos
	case "pen":
		at = world.PenPos(t.Index)
	case "stall":
		if t.Index < 0 || t.Index >= len(world.Stalls) {
			return
		}
		at = world.Stalls[t.Index]
	case "npc":
		if t.Index < 0 || t.Index > 1 {
			return
		}
		at = town.Positions(g.state.Day, g.state.Clock)[t.Index]
	default:
		return
	}
	p = g.camera.Screen(at)
	r := size * z
	border(s, p.X-r, p.Y-r, r*2, r*2, 3*z, ink)
	border(s, p.X-r, p.Y-r, r*2, r*2, 1.3*z, white)
}
