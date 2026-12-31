//go:build !js

package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Render/inspect only: copy the trusted farm state and overlay the exact
// current self pose. Never mutate the original Player/TownVisit/clock.
func mmoTownProjection(s *r.State, f client.TownFrame) (*r.State, bool) {
	return projectTown(s, f, nil)
}
func projectTown(s *r.State, f client.TownFrame, scratch *mmoSceneScratch) (*r.State, bool) {
	if s == nil || s.InTown() || s.InInterior() || f.Self.PublicActorID == "" {
		return nil, false
	}
	pos := world.Vec{X: f.Self.X, Y: f.Self.Y}
	if !r.TownSweepClear(pos, pos) {
		return nil, false
	}
	var cp *r.State
	var visit *r.TownVisit
	if scratch == nil {
		cp, visit = new(r.State), new(r.TownVisit)
	} else {
		cp, visit = &scratch.state, &scratch.town
	}
	*cp = *s
	cp.TownVisit = visit
	*visit = r.TownVisit{Zone: rc.Active().Town.ID, Content: rc.Active().Digest(), FarmReturn: s.Player}
	cp.Player = pos
	return cp, true
}
