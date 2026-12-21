package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

func (g *Game) chipRect() box { return box{g.w - 150, g.h - 39, 139, 29} }
func (g *Game) activityChip() int {
	if g.menu != playing || g.state.Area != farm.Farm {
		return 0
	}
	if world.ChestNear(world.Farm, g.state.Player) {
		return 81
	}
	if t := g.state.Target(); t.Kind == "pen" {
		return 82
	}
	return 0
}
