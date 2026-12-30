//go:build !js

package desktop

import (
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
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
	held                        protocol.Direction
	peak                        int // furthest screen feet along a continuous held axis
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
	return c.presentMotion(scope, pos, frame, now, focused, hard, protocol.DirectionStop)
}

// Clamp the *rounded, drawn* origin, not the network pose. Guard the
// maximum screen progress (not just last frame) so repeated small retreats
// cannot accumulate. Real backwards world corrections and scene resets
// rebase the guard; the camera never manufactures a different world foot.
func (c *mmoFarmCameraRuntime) presentMotion(scope mmoFarmCameraScope, pos world.Vec, frame int, now time.Time, focused, hard bool, held protocol.Direction) riverCamera {
	reset := !c.have || c.scope != scope || c.resetPending || hard ||
		c.focused != focused || now.Before(c.at) || world.Dist2(c.follow.last, pos) > 32*32
	if reset {
		c.follow.reset(pos)
		c.at, c.frame = now, frame
	} else if frame != c.frame {
		c.follow.advanceElapsed(pos, now.Sub(c.at).Seconds())
		c.at, c.frame = now, frame
	}
	next := mmoFarmCameraPixels(pos, c.follow.center)
	if !focused || !softDirection(held) {
		c.held, c.peak = protocol.DirectionStop, 0
	} else {
		axis := func(v riverCamera) (foot, screen int) {
			switch held {
			case protocol.DirectionRight:
				return v.px, v.px - v.x
			case protocol.DirectionLeft:
				return -v.px, v.x - v.px
			case protocol.DirectionDown:
				return v.py, v.py - v.y
			default:
				return -v.py, v.y - v.py
			}
		}
		oldFoot, oldScreen := axis(c.drawn)
		foot, screen := axis(next)
		if reset || foot < oldFoot {
			c.peak = screen
		} else {
			if c.held != held {
				c.peak = oldScreen
			}
			// A single display pixel of tolerance is enough for rational
			// rounding, and it is relative to the high-water mark.
			limit := c.peak - 1
			if screen < limit {
				extra := limit - screen
				switch held {
				case protocol.DirectionRight:
					next.x = max(0, next.x-extra)
				case protocol.DirectionLeft:
					next.x = min(2*r.Cols*r.Tile-1280, next.x+extra)
				case protocol.DirectionDown:
					next.y = max(-mmoFarmHUDHeight, next.y-extra)
				case protocol.DirectionUp:
					next.y = min(2*r.Rows*r.Tile-mmoFarmWorldBottom, next.y+extra)
				}
				// Rebase only a constrained axis to the actual drawn
				// origin; don't accumulate hidden catch-up debt that
				// would release as a snap on the next direction/Stop.
				if held == protocol.DirectionRight || held == protocol.DirectionLeft {
					c.follow.center.X = float64(next.x+640) / 2
				} else {
					c.follow.center.Y = float64(next.y+(mmoFarmHUDHeight+mmoFarmWorldBottom)/2) / 2
				}
				_, screen = axis(next)
			}
			c.peak = max(c.peak, screen)
		}
		c.held = held
	}
	c.scope, c.focused, c.have, c.resetPending = scope, focused, true, false
	c.drawn = next
	c.inputReady = true
	return c.drawn
}

func (g *mmoShell) presentMMOFarmCamera(pos world.Vec, now time.Time, focused, hard bool) riverCamera {
	return g.presentMMOFarmCameraMotion(pos, now, focused, hard, protocol.DirectionStop)
}

func (g *mmoShell) presentMMOFarmCameraMotion(pos world.Vec, now time.Time, focused, hard bool, held protocol.Direction) riverCamera {
	if !g.farmCameraScene() {
		// Channel chooser and non-farm scenes do not use farm HUD inset.
		g.movement.camera = mmoFarmCameraRuntime{}
		return g.preview.cameraPixelsAt(pos)
	}
	return g.movement.camera.presentMotion(g.farmCameraScope(), pos, g.frame, now, focused, hard, held)
}
