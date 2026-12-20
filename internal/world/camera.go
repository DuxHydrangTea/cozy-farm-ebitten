package world

import "math"

type Camera struct {
	Target, Offset Vec
	Zoom           float64
}

func (c Camera) Screen(p Vec) Vec { return p.Sub(c.Target).Scale(c.Zoom).Add(c.Offset) }
func (c Camera) World(p Vec) Vec {
	if c.Zoom <= 0 {
		return c.Target
	}
	return p.Sub(c.Offset).Scale(1 / c.Zoom).Add(c.Target)
}
func cameraTrack(center, from, to Vec, dt float64) Vec {
	if !(dt > 0 && dt < 1e6) {
		return center
	}
	k := dt * (math.Ln2 / 0.080)
	a := -math.Expm1(-k)
	b := 1 - a/k
	if k <= 1e-4 {
		b = k*0.5 - k*k/6
	}
	p := center.Add(from.Sub(center).Scale(a)).Add(to.Sub(from).Scale(b))
	if from.X == to.X && math.Abs(p.X-to.X) <= 0.002 {
		p.X = to.X
	}
	if from.Y == to.Y && math.Abs(p.Y-to.Y) <= 0.002 {
		p.Y = to.Y
	}
	return p
}
func cameraOffset(center, span, zoom, logical, physical float64) float64 {
	s := physical / logical
	last := max(0, math.Floor((span*zoom-logical)*s))
	return center*zoom - clamp(math.Round((center*zoom-logical/2)*s), 0, last)/s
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
	return Camera{pos, Vec{cameraOffset(pos.X, WorldW, z, w, rw), cameraOffset(pos.Y, WorldH, z, h, rh)}, z}
}
