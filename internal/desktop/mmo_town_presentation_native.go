//go:build !js

package desktop

import (
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"cozyfarm.local/golang/pkg/cozykit/animation"
	"cozyfarm.local/golang/pkg/cozykit/timing"
)

// A purely visual segment between two already accepted server poses.
// The latest authoritative TownFrame is never replaced by this sample.
// In particular this cannot be used for interaction/proximity or movement.
type mmoTownPresentation struct {
	generation, sequence, tick uint64
	channel, actor             string
	from, to                   world.Vec
	start                      time.Time
	duration                   time.Duration
	startStride, distance      float64
}

const (
	// Room simulation is 20 Hz, broadcast at 10 Hz, walk speed 105 px/s.
	// Use a conservative interpolation window and snap instead of smoothing
	// across missing/late ticks or discontinuities.
	mmoTownVisualTick      = 50 * time.Millisecond
	mmoTownVisualMaxWindow = 90 * time.Millisecond
	mmoTownVisualMaxGap    = 150 * time.Millisecond
	mmoTownVisualStep      = 5.25
)

func (v mmoTownPresentation) matches(f client.TownFrame) bool {
	return v.duration > 0 && v.generation == f.Generation &&
		v.channel == f.Snapshot.ChannelID && v.actor == f.Self.PublicActorID &&
		v.sequence == f.Snapshot.Sequence && v.tick == f.Snapshot.ServerTick
}

func (v mmoTownPresentation) sample(f client.TownFrame, now time.Time, stride float64) (world.Vec, float64) {
	pos := world.Vec{X: f.Self.X, Y: f.Self.Y}
	if !v.matches(f) || f.Self.Motion != protocol.MotionWalk || !now.Before(v.start.Add(v.duration)) {
		return pos, stride
	}
	alpha := timing.Progress(v.start, now, v.duration)
	return world.Lerp(v.from, v.to, alpha), animation.Wrap(v.startStride+v.distance*alpha, walkSpec().cycle.Length)
}

func townVisualChordClear(a, b world.Vec) bool {
	if !softFinite(a) || !softFinite(b) {
		return false
	}
	if a.X == b.X || a.Y == b.Y {
		return r.TownSweepClear(a, b)
	}
	midX := world.Vec{X: b.X, Y: a.Y}
	midY := world.Vec{X: a.X, Y: b.Y}
	return r.TownSweepClear(a, midX) && r.TownSweepClear(midX, b) &&
		r.TownSweepClear(a, midY) && r.TownSweepClear(midY, b)
}

func nextMMOTownPresentation(old mmoTownPresentation, before, after client.TownFrame, stride float64) mmoTownPresentation {
	if before.Generation == 0 || before.Generation != after.Generation ||
		before.Snapshot.ChannelID == "" || before.Snapshot.ChannelID != after.Snapshot.ChannelID ||
		before.Self.PublicActorID == "" || before.Self.PublicActorID != after.Self.PublicActorID ||
		after.Snapshot.Sequence <= before.Snapshot.Sequence || after.Snapshot.ServerTick <= before.Snapshot.ServerTick ||
		before.Received.IsZero() || after.Received.IsZero() || after.Self.Motion != protocol.MotionWalk {
		return mmoTownPresentation{}
	}
	ticks := after.Snapshot.ServerTick - before.Snapshot.ServerTick
	gap := after.Received.Sub(before.Received)
	if ticks > 3 || gap <= 0 || gap > mmoTownVisualMaxGap {
		return mmoTownPresentation{}
	}
	// Do not move backwards if a new frame arrives while a prior segment
	// is still being presented: use the latest server pose directly.
	if old.matches(before) && after.Received.Before(old.start.Add(old.duration)) {
		return mmoTownPresentation{}
	}
	a := world.Vec{X: before.Self.X, Y: before.Self.Y}
	b := world.Vec{X: after.Self.X, Y: after.Self.Y}
	distance := math.Sqrt(world.Dist2(a, b))
	if !(distance > 0 && distance <= float64(ticks)*mmoTownVisualStep+1e-6) ||
		!softAligned(after.Self.Facing, a, b) ||
		!townVisualChordClear(a, b) {
		return mmoTownPresentation{}
	}
	return mmoTownPresentation{
		generation: after.Generation, sequence: after.Snapshot.Sequence, tick: after.Snapshot.ServerTick,
		channel: after.Snapshot.ChannelID, actor: after.Self.PublicActorID,
		from: a, to: b, start: after.Received,
		duration:    min(mmoTownVisualMaxWindow, gap, time.Duration(ticks)*mmoTownVisualTick),
		startStride: stride, distance: distance,
	}
}
