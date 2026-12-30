//go:build !js

package desktop

import (
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// The farm camera is presentation only. It never participates in a reach,
// collision, lease, stop or receipt witness. Scope excludes revision: a
// checkpoint can install a new snapshot while the same scene is displayed.
type mmoFarmCameraScope struct {
	owner      mmoCommandOwner
	session    uint64
	socket     *client.FarmSocket
	generation uint64
	pose       bool
	preview    *riverGame
}

type mmoFarmCameraRuntime struct {
	scope                       mmoFarmCameraScope
	follow                      riverFollow
	at                          time.Time
	frame                       int
	drawn                       riverCamera
	have, focused, resetPending bool
	inputReady                  bool
}

func (g *mmoShell) farmCameraScope() mmoFarmCameraScope {
	m := &g.movement
	return mmoFarmCameraScope{g.commandOwner(), g.sessionEpoch, m.socket, m.pose.Generation, m.hasPose, g.preview}
}

func (g *mmoShell) farmCameraScene() bool {
	return g.farmCameraEnabled && g.preview != nil && g.preview.s != nil &&
		!g.preview.s.InTown() && !g.preview.s.InInterior() && !g.townBlocksFarm() && g.indoor.mode == ""
}

func (g *mmoShell) farmCameraDrawn() (riverCamera, bool) {
	c := &g.movement.camera
	return c.drawn, g.farmCameraScene() && c.have && c.scope == g.farmCameraScope()
}

func (g *mmoShell) farmCameraInputReady() bool {
	if !g.farmCameraEnabled {
		return true // legacy diagnostic shells
	}
	_, ok := g.farmCameraDrawn()
	return ok && g.movement.camera.inputReady
}

func mmoFarmViewportContains(x, y int) bool {
	return x >= 0 && x < 1280 && y >= mmoFarmHUDHeight && y < mmoFarmWorldBottom
}

func mmoFarmCameraPixels(pos, center world.Vec) riverCamera {
	px, py := int(math.Round(2*pos.X)), int(math.Round(2*pos.Y))
	x := max(0, min(2*r.Cols*r.Tile-1280, int(math.Round(2*center.X))-640))
	// The visible world is [top,bottom), not the full 720px canvas.
	// Both the first and last row may be fully revealed under the fixed HUD.
	y := max(-mmoFarmHUDHeight, min(2*r.Rows*r.Tile-mmoFarmWorldBottom,
		int(math.Round(2*center.Y))-(mmoFarmHUDHeight+mmoFarmWorldBottom)/2))
	return riverCamera{x, y, px, py}
}

// Late presentation update: the visual handoff is intentionally sampled only
// on an actual Draw. Follow that exact sample at most once per Update frame;
// additional Draws only update the feet, not the camera filter. A skipped
// Draw does not advance hidden handoff state. Never integrate a long pause.
func (c *mmoFarmCameraRuntime) present(scope mmoFarmCameraScope, pos world.Vec, frame int, now time.Time, focused, hard bool) riverCamera {
	reset := !c.have || c.scope != scope || c.resetPending || hard ||
		c.focused != focused || now.Before(c.at) || world.Dist2(c.follow.last, pos) > 32*32
	if reset {
		c.follow.reset(pos)
		c.at, c.frame = now, frame
	} else if frame != c.frame {
		c.follow.advanceElapsed(pos, now.Sub(c.at).Seconds())
		c.at, c.frame = now, frame
	}
	c.scope, c.focused, c.have, c.resetPending = scope, focused, true, false
	c.drawn = mmoFarmCameraPixels(pos, c.follow.center)
	c.inputReady = true
	return c.drawn
}

func (g *mmoShell) presentMMOFarmCamera(pos world.Vec, now time.Time, focused, hard bool) riverCamera {
	if !g.farmCameraScene() {
		// Channel chooser and non-farm scenes do not use farm HUD inset.
		g.movement.camera = mmoFarmCameraRuntime{}
		return g.preview.cameraPixelsAt(pos)
	}
	return g.movement.camera.present(g.farmCameraScope(), pos, g.frame, now, focused, hard)
}
