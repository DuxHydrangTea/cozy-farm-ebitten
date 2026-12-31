package world

import (
	"math"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
)

type Camera struct {
	Target, Offset Vec
	Zoom           float64
}

func (c Camera) transform() camera.Transform {
	return camera.Transform{Target: geometry.Vec2(c.Target), Offset: geometry.Vec2(c.Offset), Zoom: c.Zoom}
}
func (c Camera) Screen(p Vec) Vec { return Vec(c.transform().Screen(geometry.Vec2(p))) }
func (c Camera) World(p Vec) Vec  { return Vec(c.transform().World(geometry.Vec2(p))) }

func cameraTrack(center, from, to Vec, dt float64) Vec {
	if !(dt > 0 && dt < 1e6) {
		return center
	}
	follow := camera.Follow{Rate: math.Ln2 / 0.080, Snap: 0.002}
	return Vec(follow.Track(geometry.Vec2(center), geometry.Vec2(from), geometry.Vec2(to), dt))
}

// FitCamera is renderer-independent; retain Target between samples. Set cut on
// spawn, teleport, resize discontinuities or reduced motion, as in player_camera.odin.
func FitCamera(center, from, player Vec, dt, w, h, rw, rh float64, overview, cut bool) Camera {
	for _, n := range []float64{w, h, rw, rh} {
		if !(n > 0 && n <= 1e6) {
			return Camera{}
		}
	}
	normal := max(w/1280, h/720)
	desired := 2 * max(1, normal)
	if overview {
		desired = normal * 0.78
	}
	z := max(w/WorldW, h/WorldH, desired)
	l := Vec{min(WorldW/2, w/(2*z)), min(WorldH/2, h/(2*z))}
	keep := func(v Vec) Vec { return Vec{clamp(v.X, l.X, WorldW-l.X), clamp(v.Y, l.Y, WorldH-l.Y)} }
	goal := keep(player)
	pos := goal
	if !cut {
		pos = keep(cameraTrack(keep(center), keep(from), goal, dt))
	}
	return Camera{pos, Vec{camera.PixelOffset(pos.X, WorldW, z, w, rw), camera.PixelOffset(pos.Y, WorldH, z, h, rh)}, z}
}
