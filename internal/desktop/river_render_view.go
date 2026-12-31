package desktop

import (
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Renderers can bind a synchronous, read-only projection without changing
// the snapshot used by commands, hit validation and movement. The town
// camera may interpolate between poses, while state.Player stays exact.
type riverRenderView struct {
	state        *r.State
	town         *riverMMOTown
	townPosition *world.Vec
}

func (g *riverGame) renderState() *r.State {
	if g.renderView.state != nil {
		return g.renderView.state
	}
	return g.s
}

func (g *riverGame) renderTown() *riverMMOTown {
	if g.renderView.town != nil {
		return g.renderView.town
	}
	return g.mmoTown
}

// Stack discipline matters for nested camera/export draws and panic cleanup.
// Only the view is borrowed. The renderer, its caches and atomics stay put.
func (g *riverGame) withRenderView(view riverRenderView, draw func()) {
	previous := g.renderView
	g.renderView = view
	defer func() { g.renderView = previous }()
	draw()
}
