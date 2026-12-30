package prediction

import (
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

func rebindFixture(t *testing.T) (*Predictor, Scope, Intent, Observation) {
	t.Helper()
	p := seed(t, farmScope, start, open)
	i := p.Advance(farmScope, t0, held(protocol.DirectionRight), open)
	bind(t, p, farmScope, i, 1)
	p.Advance(farmScope, at(50), held(i.Direction), open)
	next := farmScope
	next.Revision++
	next.Geometry++
	o := moved(next, 12, 1, 1, 1, i.Direction, start.Add(world.Vec{X: 2 * StepPixels}), at(100))
	return p, next, i, o
}

func TestFarmRebindRevisionFreshSweptHeldIntent(t *testing.T) {
	p, next, intent, o := rebindFixture(t)
	// One already completed step plus an unfinished local leg existed on
	// the old snapshot. New authority covers the held edge, not the local
	// step IDs. Do not replay either old leg on the new snapshot.
	if !p.RebindRevision(next, o, at(110), open) {
		t.Fatal("safe rebind rejected", p.Status())
	}
	s := p.Status()
	if s.NeedsNeutral || s.NeedsFresh || s.IntentID != intent.ID || s.PendingSteps != 0 || s.UsedSteps != 0 || s.ServerTick != 12 {
		t.Fatal("continuity/ledger", s)
	}
	inactive(t, p, farmScope, at(110), open)
	if got := p.Advance(next, at(110), held(intent.Direction), open); got != intent {
		t.Fatal("held intent reset", got)
	}
	v := sample(t, p, next, at(126), open)
	if !v.Moving || v.Position.X <= o.Position.X || world.Dist2(v.Position, o.Position) > MaxAheadPixels*MaxAheadPixels {
		t.Fatal("first new scoped leg", v)
	}
	if p.Status().UsedSteps != 1 {
		t.Fatal("replayed old step")
	}
}

func TestFarmRebindRevisionRejectsUnsafeScopeAndPath(t *testing.T) {
	for _, name := range []string{"owner-epoch", "generation", "same-revision", "unchanged-geometry", "stale", "duplicate", "wrong-direction", "unprocessed", "busy", "blocked-old-leg", "blocked-new-path", "neutral-latch", "old-correction", "teleport"} {
		t.Run(name, func(t *testing.T) {
			p, next, _, o := rebindFixture(t)
			sw := Sweep(open)
			now := at(110)
			switch name {
			case "owner-epoch":
				next.Epoch++
			case "generation":
				next.Generation++
			case "same-revision":
				next.Revision = farmScope.Revision
			case "unchanged-geometry":
				next.Geometry = farmScope.Geometry
			case "stale":
				now = t0.Add(300 * time.Millisecond)
			case "duplicate":
				o.Tick = p.anchor.Tick
			case "wrong-direction":
				o.Boundary.EffectiveDirection = protocol.DirectionLeft
				o.Facing = protocol.DirectionLeft
			case "unprocessed":
				o.Boundary.EffectiveSeq = 0
			case "busy":
				o.Boundary.Disposition = Busy
				o.Moving = false
				o.Boundary.EffectiveDirection = protocol.DirectionStop
			case "blocked-old-leg":
				o.Position.X = start.X + StepPixels
				sw = func(a, b world.Vec) bool { return open(a, b) && a.X <= 108 && b.X <= 108 }
			case "blocked-new-path":
				sw = func(a, b world.Vec) bool { return open(a, b) && !(a.X == o.Position.X && b.X == o.Position.X) }
			case "neutral-latch":
				p.needNeutral = true
			case "old-correction":
				p.corr = correction{offset: world.Vec{Y: 2}, start: at(100)}
			case "teleport":
				o.Position.X += 50
			}
			o.Scope = next
			before := *p
			if p.RebindRevision(next, o, now, sw) || *p != before {
				t.Fatal("unsafe rebind accepted or mutated old scope", p.Status())
			}
		})
	}
}
