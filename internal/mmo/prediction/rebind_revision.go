package prediction

import (
	"time"

	"cozyfarm.local/golang/internal/world"
)

// RebindRevision resumes an already established, transport-bound held farm
// direction on a strictly newer independently validated snapshot. Nothing is
// sampled on the old geometry during the refresh. The adapter must prove
// continuous input/focus, the exact owner/session/socket/lease and a matching
// new private observation before calling. A failed proof leaves p unchanged;
// the caller retires that scope and takes the normal neutral/fresh fallback.
//
// No old speculative displacement is replayed: every retained history segment
// is swept against the NEW geometry. Re-anchor at the proven server feet,
// not an old speculative/correction offset; the desktop handoff owns the
// actual displayed feet. The next Advance plans one new leg.
func (p *Predictor) RebindRevision(next Scope, o Observation, now time.Time, sweep Sweep) bool {
	old := p.scope
	if !old.valid() || !next.valid() || old.Mode != Farm || next.Mode != Farm ||
		next.Epoch != old.Epoch || next.Generation != old.Generation || next.Geometry == old.Geometry ||
		next.Revision <= old.Revision || o.Scope != next || !p.have || !p.active ||
		p.needNeutral || p.needFresh || p.waitBoundary || p.budgetWait || p.blocked ||
		!p.fresh(now) || now.Before(p.lastNow) || !p.anchor.Boundary.Verified ||
		p.anchor.Boundary.Coverage.Known || o.Boundary.Coverage.Known ||
		o.Tick <= p.anchor.Tick || !o.Received.After(p.anchor.Received) ||
		o.Received.After(now) || now.Sub(o.Received) >= MaxHorizon ||
		!p.validBoundary(o) || !o.Boundary.Verified || o.Boundary.Disposition != Moved ||
		!cardinal(p.intent.Direction) || p.firstSent == 0 ||
		o.Boundary.EffectiveDirection != p.intent.Direction || o.Boundary.EffectiveSeq < p.firstSent {
		return false
	}
	dir := p.intent.Direction
	d := offset(dir)
	// Neither a teleport nor a reverse server path can be hidden as a
	// revision transition. All old feet and the local projected envelope
	// must still be valid when checked against the installed new snapshot.
	delta := o.Position.Sub(p.anchor.Position)
	maxTravel := StepPixels * float64(o.Tick-p.anchor.Tick)
	if delta.X*d.X+delta.Y*d.Y < 0 || world.Dist2(o.Position, p.anchor.Position) > maxTravel*maxTravel+1e-8 ||
		!clearSweep(sweep, p.anchor.Position, o.Position) || !clearSweep(sweep, o.Position, o.Position) ||
		!p.bounded(p.sim) || !clearSweep(sweep, p.anchor.Position, p.sim) {
		return false
	}
	// History is a bounded sequence of complete steps of this current
	// intent. Walk it backward from sim, checking each old segment. The
	// partial leg remains distinct and never counts as a completed step.
	pos := p.sim
	for i := p.count - 1; i >= 0; i-- {
		rec := p.history[i]
		from := pos.Sub(d)
		if rec.intent != p.intent.ID || rec.direction != dir ||
			now.Before(rec.end) || now.Sub(rec.end) >= MaxHorizon ||
			!clearSweep(sweep, from, pos) || !p.bounded(from) {
			return false
		}
		pos = from
	}
	if !p.leg.start.IsZero() && (p.leg.from != p.sim || p.leg.to != p.sim.Add(d) ||
		!p.bounded(p.leg.to) || !clearSweep(sweep, p.leg.from, p.leg.to)) {
		return false
	}
	off := p.correctionAt(now)
	if off != (world.Vec{}) && !p.leg.start.IsZero() {
		from, to := p.leg.from.Add(off), p.leg.to.Add(off)
		if !parallel(off, dir) || !p.bounded(from) || !p.bounded(to) ||
			!clearSweep(sweep, p.leg.from, from) || !clearSweep(sweep, from, to) || !clearSweep(sweep, p.leg.to, to) {
			return false
		}
	}
	v, ok := p.Sample(old, now, sweep)
	sim := p.simAt(now)
	// Sample may drop an unsafe correction. A revision rebind is stricter:
	// don't silently preserve a formerly predicted visual if that offset is
	// no longer valid on the new geometry.
	if !ok || !parallel(p.correctionAt(now), dir) || !parallel(v.Position.Sub(o.Position), dir) ||
		v.Position != sim.Add(p.correctionAt(now)) ||
		world.Dist2(v.Position, o.Position) > MaxCorrectionPixels*MaxCorrectionPixels ||
		!clearSweep(sweep, o.Position, v.Position) {
		return false
	}
	p.scope = next
	p.anchor = o
	p.clearMotion()
	p.used = 0
	p.waitBoundary, p.budgetWait = false, false
	p.active = true
	p.lastNow, p.lastUpdate = now, now
	// The last private sample is not necessarily the last actual Draw.
	// Leave correction zero; the desktop handoff starts from a verified
	// authoritative display entry, not an unrendered old projection.
	return true
}
