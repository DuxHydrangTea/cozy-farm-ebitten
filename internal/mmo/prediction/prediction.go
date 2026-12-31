// Package prediction models ONLY the local actor's detached visual feet.
// It never owns a State, a socket, authentication, or a command gate. Its
// samples must never be used for reach, collision authority, portal/fishing,
// cadence, persistence, or remote players. One game Update thread owns it.
package prediction

import (
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

const (
	// Both exact farm and town V1 servers currently operate at 20 Hz, 105
	// native px/s. Tests pin these values to server constants.
	StepDuration        = 50 * time.Millisecond
	StepPixels          = 5.25
	MaxHorizon          = 250 * time.Millisecond
	MaxSteps            = int(MaxHorizon / StepDuration)
	MaxAheadPixels      = StepPixels * float64(MaxSteps)
	CorrectionDuration  = 100 * time.Millisecond
	MaxCorrectionPixels = 16.0
)

type Mode uint8

const (
	Farm Mode = iota + 1
	Town
)

// Scope is assembled from the ACTIVE validated lease and installed geometry,
// not from a pose received from an old socket. Epoch is an opaque local
// account/session/mode/connection epoch; never put it on the wire. Generation
// is the validated lease generation. Geometry is a local identity that changes
// when collision content changes. Revision is the loaded farm revision (0
// for town). Town additionally uses the exact joined channel.
type Scope struct {
	Epoch, Generation, Geometry uint64
	Revision                    int64
	Mode                        Mode
	Channel                     string
}

func (s Scope) valid() bool {
	return s.Epoch != 0 && s.Generation != 0 && s.Geometry != 0 && s.Revision >= 0 &&
		((s.Mode == Farm && s.Channel == "") || (s.Mode == Town && s.Channel != "" && s.Revision == 0))
}

// Disposition describes the last effective tick, not the accepted message.
// Unknown/Busy/TimedOut/Skipped/Suspended never enable prediction.
type Disposition uint8

const (
	Unknown Disposition = iota
	Idle
	Moved
	Blocked
	Busy
	TimedOut
	Skipped
	Suspended
)

// Coverage is optional and only valid when the adapter has a PROVEN exact
// correspondence between committed effective ticks and this local history.
// Through is the last local completed-step ID represented by the anchor;
// all higher IDs are known not represented. Do NOT infer this from AckSeq,
// ServerTick differences, RTT or frame sequence. V1 does not provide it.
type Coverage struct {
	Known   bool
	Through uint64
}

// Boundary is a tentative local observation interface, NOT a wire DTO. The
// transport adapter sets Verified only after negotiated self metadata proves
// the disposition, effective direction/seq/tick and accepted sequence. The
// transport validates SentThrough (actual successfully sent/reserved ceiling
// against which this accepted frame was checked); it is NOT a tick count.
// Leave Verified false with legacy packets; they must use legacy rendering.
type Boundary struct {
	Verified                                              bool
	AcceptedSeq, EffectiveSeq, EffectiveTick, SentThrough uint64
	EffectiveDirection                                    protocol.Direction
	Disposition                                           Disposition
	Coverage                                              Coverage
}

type Observation struct {
	Scope    Scope
	Tick     uint64
	Received time.Time // actual receipt on local monotonic clock, not Update time
	Position world.Vec
	Facing   protocol.Direction
	Moving   bool
	Boundary Boundary
}

// Sweep is the exact read-only server-compatible collision geometry for the
// current Scope (farm State.FarmSweepClear / town TownSweepClear). It must not
// mutate anything. This package checks cardinal segments and does not perform
// pathfinding or guess a partial step through an obstructed destination.
type Sweep func(from, to world.Vec) bool

// Control.Allowed must include every existing input/cadence/focus/modal/mode/
// revision gate. PhysicalNeutral is the actual focused key-neutral witness,
// not merely the synthetic Stop returned by a blocked input helper.
type Control struct {
	Allowed, PhysicalNeutral bool
	Direction                protocol.Direction
}

// Intent is local correlation metadata for the current direction edge. A
// keepalive has the SAME intent ID. No ID or direction is sent by this package.
type Intent struct {
	ID        uint64
	Direction protocol.Direction
}

// Sent correlates the actual successful/reserved-write-completed sequence to
// its true direction-edge ID. Never guess the next sequence for prediction.
type Sent struct {
	Scope              Scope
	IntentID, Sequence uint64
	Direction          protocol.Direction
}

// Visual is valid for drawing/camera/animation only. If Sample returns false,
// callers use their existing authoritative presentation/freeze path instead.
type Visual struct {
	Position world.Vec
	Facing   protocol.Direction
	Moving   bool
}
type Status struct {
	Active, NeedsNeutral, NeedsFresh, SoftWaiting      bool
	Scope                                              Scope
	ServerTick, LocalStep, LastCompletedStep, IntentID uint64
	PendingSteps, UsedSteps                            int
}

type interval struct {
	id, intent uint64
	direction  protocol.Direction
	end        time.Time
}
type segment struct {
	from, to   world.Vec
	start, end time.Time
	record     interval
}
type correction struct {
	offset world.Vec
	start  time.Time
}

type Predictor struct {
	scope                                                             Scope
	anchor                                                            Observation
	have, active, needNeutral, needFresh, waitBoundary, budgetWait    bool
	lastNow, lastUpdate                                               time.Time
	intent                                                            Intent
	nextIntent, nextStep, lastCompleted, firstSent, lastSent, covered uint64
	// Bounded completed local steps for CURRENT held direction only.
	history     [MaxSteps]interval
	count, used int
	sim         world.Vec
	leg         segment
	corr        correction
	blocked     bool
}

func (p *Predictor) Status() Status {
	return Status{Active: p.active, NeedsNeutral: p.needNeutral, NeedsFresh: p.needFresh, SoftWaiting: p.budgetWait, Scope: p.scope, ServerTick: p.anchor.Tick, LocalStep: p.nextStep, LastCompletedStep: p.lastCompleted, IntentID: p.intent.ID, PendingSteps: p.count, UsedSteps: p.used}
}

// Reset is appropriate on disconnect/logout or a removed renderer. A new
// Scope will still require a fresh pose and physical neutral frame.
func (p *Predictor) Reset() { *p = Predictor{needNeutral: true, needFresh: true} }
func (p *Predictor) expect(s Scope) bool {
	if p.scope != s {
		p.Reset()
		p.scope = s
	}
	return s.valid()
}

// RebindRevision advances Revision in-place on an active Scope when the server
// proves a pose-only checkpoint preserved identical collision geometry, lease
// generation, mode, and epoch.
func (p *Predictor) RebindRevision(s Scope) bool {
	if !s.valid() || p.scope.Epoch != s.Epoch || p.scope.Generation != s.Generation ||
		p.scope.Geometry != s.Geometry || p.scope.Mode != s.Mode || p.scope.Channel != s.Channel ||
		s.Revision <= p.scope.Revision {
		return false
	}
	p.scope = s
	if p.have {
		p.anchor.Scope = s
	}
	return true
}
func (p *Predictor) clearMotion() {
	p.active = false
	p.leg = segment{}
	p.corr = correction{}
	p.sim = p.anchor.Position
	clear(p.history[:])
	p.count = 0
	p.blocked = false
}
func (p *Predictor) interrupt() {
	p.clearMotion()
	p.needNeutral, p.needFresh = true, true
	p.waitBoundary = false
	p.budgetWait = false
	p.intent = Intent{Direction: protocol.DirectionStop}
	p.firstSent = 0
}
func (p *Predictor) clock(now time.Time) bool {
	if now.IsZero() || (!p.lastNow.IsZero() && now.Before(p.lastNow)) {
		p.interrupt()
		return false
	}
	p.lastNow = now
	return true
}
func finite(p world.Vec) bool {
	return !math.IsNaN(p.X) && !math.IsNaN(p.Y) && !math.IsInf(p.X, 0) && !math.IsInf(p.Y, 0)
}
func movingDir(d protocol.Direction) bool { return d.IsMoving() }
func validDir(d protocol.Direction) bool  { return d.IsValid() }
func axis(a, b world.Vec) bool            { return a.X == b.X || a.Y == b.Y }
func clearSweep(s Sweep, a, b world.Vec) bool {
	if s == nil || !finite(a) || !finite(b) {
		return false
	}
	if axis(a, b) {
		return s(a, b)
	}
	// Diagonal legs are checked as axis-separated sub-segments (matching
	// river.StepMMOAxisSeparated), never cutting through a blocked corner.
	midX := world.Vec{X: b.X, Y: a.Y}
	if s(a, midX) && s(midX, b) {
		return true
	}
	midY := world.Vec{X: a.X, Y: b.Y}
	return s(a, midY) && s(midY, b)
}
func offset(d protocol.Direction) world.Vec {
	dx, dy := d.StepDelta(StepPixels)
	return world.Vec{X: dx, Y: dy}
}
func stepSim(from world.Vec, d protocol.Direction, sweep Sweep) (world.Vec, bool) {
	if sweep == nil || !finite(from) || !d.IsMoving() {
		return from, false
	}
	dx, dy := d.StepDelta(StepPixels)
	cur := from
	moved := false
	if dx != 0 {
		next := world.Vec{X: cur.X + dx, Y: cur.Y}
		if sweep(cur, next) {
			cur = next
			moved = true
		}
	}
	if dy != 0 {
		next := world.Vec{X: cur.X, Y: cur.Y + dy}
		if sweep(cur, next) {
			cur = next
			moved = true
		}
	}
	return cur, moved
}
func parallel(v world.Vec, d protocol.Direction) bool {
	if !d.IsDiagonal() {
		return (v.X == 0 && (d == protocol.DirectionUp || d == protocol.DirectionDown)) ||
			(v.Y == 0 && (d == protocol.DirectionLeft || d == protocol.DirectionRight))
	}
	// Diagonal movement can slide along an axis-aligned wall or settle 2D
	// sub-tick offsets; magnitude, horizon, and clearSweep remain enforced.
	return finite(v)
}
func (p *Predictor) bounded(v world.Vec) bool {
	return finite(v) && world.Dist2(v, p.anchor.Position) <= MaxAheadPixels*MaxAheadPixels+1e-8
}
func (p *Predictor) fresh(now time.Time) bool {
	age := now.Sub(p.anchor.Received)
	return p.have && age >= 0 && age < MaxHorizon
}
func (p *Predictor) simAt(now time.Time, sweep Sweep) world.Vec {
	if p.leg.start.IsZero() {
		return p.sim
	}
	x := math.Max(0, math.Min(1, float64(now.Sub(p.leg.start))/float64(StepDuration)))
	chord := p.leg.from.Add(p.leg.to.Sub(p.leg.from).Scale(x))
	if axis(p.leg.from, p.leg.to) || sweep == nil || clearSweep(sweep, chord, chord) {
		return chord
	}
	// Corner-hugging diagonal step: stepSim stepped strictly X-then-Y
	// (from -> midX -> to), so when the straight chord clips an obstacle
	// corner, interpolate smoothly along that exact unobstructed L-path.
	midX := world.Vec{X: p.leg.to.X, Y: p.leg.from.Y}
	dx := math.Abs(p.leg.to.X - p.leg.from.X)
	dy := math.Abs(p.leg.to.Y - p.leg.from.Y)
	total := dx + dy
	if total <= 1e-9 {
		return p.leg.to
	}
	split := dx / total
	if x <= split && split > 1e-9 {
		return p.leg.from.Add(midX.Sub(p.leg.from).Scale(x / split))
	}
	if 1-split > 1e-9 {
		return midX.Add(p.leg.to.Sub(midX).Scale((x - split) / (1 - split)))
	}
	return p.leg.to
}
func (p *Predictor) correctionAt(now time.Time) world.Vec {
	if p.corr.start.IsZero() {
		return world.Vec{}
	}
	x := math.Max(0, math.Min(1, 1-float64(now.Sub(p.corr.start))/float64(CorrectionDuration)))
	return p.corr.offset.Scale(x)
}

// Sample performs no world mutation, no time/state advancement, and no sends.
// Draw can sample at display rate between game Updates; absent a planned
// segment there is no extrapolation. Fail closed on wrong or stale scope.
func (p *Predictor) Sample(s Scope, now time.Time, sweep Sweep) (Visual, bool) {
	if s != p.scope || !p.have || !s.valid() {
		return Visual{}, false
	}
	fallback := Visual{Position: p.anchor.Position, Facing: p.anchor.Facing}
	if !p.active || p.needNeutral || p.needFresh || p.waitBoundary || !p.fresh(now) || now.Before(p.lastNow) {
		return fallback, false
	}
	sim := p.simAt(now, sweep)
	if !p.bounded(sim) || !clearSweep(sweep, sim, sim) || !p.leg.start.IsZero() && !clearSweep(sweep, p.leg.from, p.leg.to) {
		return fallback, false
	}
	pos := sim.Add(p.correctionAt(now))
	if !p.bounded(pos) || !clearSweep(sweep, sim, pos) {
		pos = sim
	} // snap, never blend through a wall
	moving := !p.leg.start.IsZero() && p.leg.from != p.leg.to &&
		(now.Before(p.leg.end) || (!p.blocked && movingDir(p.intent.Direction) && now.Sub(p.leg.end) < StepDuration))
	face := p.intent.Direction
	if !movingDir(face) {
		face = p.anchor.Facing
	}
	return Visual{pos, face, moving}, true
}

func (p *Predictor) retireCompleted(now time.Time) bool {
	if p.leg.start.IsZero() || now.Before(p.leg.end) {
		return true
	}
	// A stalled client must not dump missed simulation steps. Only the ONE
	// already planned leg can complete; a full missed tick interrupts.
	if now.Sub(p.leg.end) >= StepDuration {
		p.interrupt()
		return false
	}
	p.sim = p.leg.to
	if p.count >= len(p.history) {
		p.interrupt()
		return false
	}
	p.history[p.count] = p.leg.record
	p.count++
	p.lastCompleted = p.leg.record.id
	p.leg = segment{}
	return true
}

func (p *Predictor) validBoundary(o Observation) bool {
	b := o.Boundary
	if !b.Verified {
		return !b.Coverage.Known
	} // explicit legacy fallback
	if b.SentThrough > math.MaxInt64 || b.AcceptedSeq > b.SentThrough || b.EffectiveSeq > b.AcceptedSeq || b.EffectiveTick > o.Tick || !validDir(b.EffectiveDirection) {
		return false
	}
	if p.have && p.anchor.Boundary.Verified && (b.AcceptedSeq < p.anchor.Boundary.AcceptedSeq || b.EffectiveTick < p.anchor.Boundary.EffectiveTick) {
		return false
	}
	if b.Coverage.Known && (b.Coverage.Through > p.lastCompleted || b.Coverage.Through < p.covered) {
		return false
	}
	switch b.Disposition {
	case Idle:
		return !o.Moving && b.EffectiveDirection == protocol.DirectionStop && b.EffectiveTick == o.Tick
	case Moved:
		return o.Moving && movingDir(b.EffectiveDirection) && b.EffectiveSeq != 0 && b.EffectiveDirection == o.Facing && b.EffectiveTick == o.Tick
	case Blocked:
		return !o.Moving && movingDir(b.EffectiveDirection) && b.EffectiveSeq != 0 && b.EffectiveDirection == o.Facing && b.EffectiveTick == o.Tick
	case Busy, TimedOut, Skipped, Suspended, Unknown:
		return !o.Moving
	}
	return false
}
func (p *Predictor) startCorrection(old world.Vec, now time.Time, sweep Sweep) {
	p.corr = correction{}
	e := old.Sub(p.sim)
	// Only blend small cardinal corrections parallel to the held direction.
	// Diagonal/large/unsafe changes snap to the new valid projection.
	if e == (world.Vec{}) || world.Dist2(old, p.sim) > MaxCorrectionPixels*MaxCorrectionPixels || !parallel(e, p.intent.Direction) || !p.bounded(old) || !clearSweep(sweep, p.sim, old) {
		return
	}
	p.corr = correction{e, now}
}

// Observe installs only strictly newer, validated, currently-scoped poses.
// This must be called even when prediction is disabled, so it can wait for
// negotiated evidence/fresh recovery. Duplicate/reordered/foreign frames do
// not extend the horizon. Return true only if the observation was accepted.
func (p *Predictor) Observe(expected Scope, o Observation, now time.Time, sweep Sweep) bool {
	if !p.expect(expected) || o.Scope != expected {
		return false
	}
	if p.have && (o.Tick <= p.anchor.Tick || !o.Received.IsZero() && o.Received.Before(p.anchor.Received)) {
		return false
	}
	// A newer current-scope frame with invalid/ambiguous evidence must stop
	// the old prediction immediately without falsely renewing authority.
	// Duplicate/reordered/foreign frames above remain pure no-ops.
	if now.IsZero() || o.Received.IsZero() || o.Received.After(now) || !finite(o.Position) || !movingDir(o.Facing) || !p.validBoundary(o) || !p.clock(now) {
		p.interrupt()
		return false
	}
	old, hadVisual := p.Sample(expected, now, sweep)
	// Save only completed local intervals from a fresh active projection. A
	// partial segment cannot be replayed as a full authoritative-equivalent
	// step, and a direction edge already discarded superseded history.
	var previous [MaxSteps]interval
	n := 0
	if p.active && p.fresh(now) && p.retireCompleted(now) {
		previous = p.history
		n = p.count
	}
	p.anchor = o
	p.have = true
	p.used = 0
	p.clearMotion()
	p.waitBoundary = false
	b := o.Boundary
	if b.Coverage.Known {
		p.covered = b.Coverage.Through
	}
	if !p.fresh(now) || !clearSweep(sweep, o.Position, o.Position) {
		p.interrupt()
		return true
	}
	if !b.Verified || b.Disposition == Unknown || b.Disposition == Busy || b.Disposition == TimedOut || b.Disposition == Skipped || b.Disposition == Suspended {
		p.interrupt()
		return true
	}
	p.needFresh = false
	if b.Disposition == Blocked {
		// Never replay across a server-observed reject. A NEW direction edge
		// may try a different clear sweep from this anchor, not old history.
		p.blocked = true
		return true
	}
	if p.needNeutral || !movingDir(p.intent.Direction) {
		return true
	}
	// Classify without inventing a movement count from seq or clock delta.
	// A successfully written current edge newer than AcceptedSeq is known
	// absent from this anchor. If accepted and effectively sampled, rebase
	// directly onto the anchor and start future prediction, not old steps.
	pending := p.firstSent != 0 && p.firstSent > b.AcceptedSeq
	sampled := p.firstSent != 0 && b.EffectiveSeq >= p.firstSent && b.EffectiveDirection == p.intent.Direction
	// A full bounded sequence of this one proven edge may have run
	// ahead of delayed processed evidence. Do not replay or plan more
	// while it remains pending. Only a fresh effectively sampled
	// matching direction releases the soft wait; hard safety gates
	// above still interrupt, require neutral, and discard history.
	if p.budgetWait {
		if !sampled {
			p.waitBoundary = true
			return true
		}
		p.budgetWait = false
	}
	// Even an optional exact history prefix cannot turn a sampled Stop or
	// opposite effective direction into successful movement for this edge.
	// A stopped/nonmatching current input remains fallback until new evidence.
	if p.firstSent != 0 && b.EffectiveSeq >= p.firstSent && b.EffectiveDirection != p.intent.Direction {
		p.waitBoundary = true
		return true
	}
	if !b.Coverage.Known && !pending && !sampled {
		// Provisional, unbound or accepted-but-not-effectively-sampled input.
		// Require a newer unambiguous observation or a genuine direction edge.
		p.waitBoundary = true
		return true
	}
	for _, rec := range previous[:n] {
		if rec.intent != p.intent.ID || rec.direction != p.intent.Direction || now.Sub(rec.end) < 0 || now.Sub(rec.end) >= MaxHorizon {
			continue
		}
		if b.Coverage.Known {
			if rec.id <= b.Coverage.Through {
				continue
			}
		} else if !pending {
			continue
		}
		q, moved := stepSim(p.sim, rec.direction, sweep)
		if !moved || p.used >= MaxSteps || !p.bounded(q) || !clearSweep(sweep, p.sim, q) {
			p.clearMotion()
			p.waitBoundary = true
			return true
		}
		p.sim = q
		p.history[p.count] = rec
		p.count++
		p.used++
	}
	p.active = true
	if hadVisual {
		p.startCorrection(old.Position, now, sweep)
	}
	return true
}

// RecordSent is called on the owning Update thread with transport-proven exact
// binding of a direction edge to a send seq. Same-edge keepalives do not alter
// the first bound seq, local timer, record count or displacement budget.
func (p *Predictor) RecordSent(sent Sent) bool {
	if sent.Scope != p.scope || sent.IntentID == 0 || sent.IntentID != p.intent.ID || sent.Direction != p.intent.Direction || sent.Sequence == 0 || sent.Sequence > math.MaxInt64 || sent.Sequence <= p.lastSent {
		return false
	}
	p.lastSent = sent.Sequence
	if p.firstSent == 0 {
		p.firstSent = sent.Sequence
	}
	return true
}

func (p *Predictor) newEdge(d protocol.Direction, now time.Time, sweep Sweep) bool {
	if p.nextIntent == math.MaxUint64 {
		p.interrupt()
		return false
	}
	// Cancel unfinished old leg at its actual visual fraction, not a full
	// extra step. Superseded direction history is never replayed; the same
	// anchor budget remains consumed even if the user spams direction edges.
	oldCorr, oldOff := p.corr, p.correctionAt(now)
	if p.active {
		p.sim = p.simAt(now, sweep)
	} else {
		p.sim = p.anchor.Position
	}
	p.leg = segment{}
	p.corr = correction{}
	// Preserve an already checked small correction on same-axis reversal;
	// do not restart its timer. Cross-axis motion cannot reuse its envelope.
	if p.active && movingDir(d) && oldOff != (world.Vec{}) && parallel(oldOff, d) && p.bounded(p.sim.Add(oldOff)) && clearSweep(sweep, p.sim, p.sim.Add(oldOff)) {
		p.corr = oldCorr
	}
	clear(p.history[:])
	p.count = 0
	p.nextIntent++
	p.intent = Intent{p.nextIntent, d}
	p.firstSent = 0
	p.waitBoundary = false
	p.budgetWait = false
	p.blocked = false
	return true
}
func (p *Predictor) plan(at time.Time, sweep Sweep) bool {
	if p.used >= MaxSteps || p.nextStep == math.MaxUint64 {
		// Do not add a sixth step or replay indefinitely. A continuously
		// held, transport-bound edge which has consumed exactly its five
		// completed intervals on a still-fresh verified anchor may
		// wait for the next authoritative processed sample. Unbound or
		// superseded-edge budget exhaustion and overflow stay hard-latched.
		if p.nextStep != math.MaxUint64 && p.count == MaxSteps &&
			p.firstSent != 0 && movingDir(p.intent.Direction) &&
			p.anchor.Boundary.Verified && p.fresh(at) {
			p.clearMotion()
			p.waitBoundary = true
			p.budgetWait = true
			return false
		}
		p.interrupt()
		return false
	}
	q, moved := stepSim(p.sim, p.intent.Direction, sweep)
	if !moved || !p.bounded(q) || !clearSweep(sweep, p.sim, q) {
		p.blocked = true
		p.corr = correction{}
		return false
	}
	// A decaying correction offset may otherwise move the visual segment
	// outside the collision-checked swept interval. Check the whole axis
	// envelope, or snap the correction away before starting this leg.
	off := p.correctionAt(at)
	if off != (world.Vec{}) {
		a, b := p.sim.Add(off), q.Add(off)
		if !parallel(off, p.intent.Direction) || !p.bounded(a) || !p.bounded(b) || !clearSweep(sweep, p.sim, a) || !clearSweep(sweep, a, b) || !clearSweep(sweep, q, b) {
			p.corr = correction{}
		}
	} else {
		p.corr = correction{}
	}
	p.nextStep++
	p.used++
	end := at.Add(StepDuration)
	p.leg = segment{p.sim, q, at, end, interval{p.nextStep, p.intent.ID, p.intent.Direction, end}}
	return true
}

// Advance is the only place that plans a new local simulation leg, at most
// one per Update. Input edges start a 50ms bounded visual segment immediately
// from a fresh known anchor even before asynchronous send correlation.
// Returned Intent is correlation metadata only; existing transport/gates
// remain responsible for deciding if/when the direction is actually sent.
func (p *Predictor) Advance(expected Scope, now time.Time, c Control, sweep Sweep) Intent {
	stop := Intent{Direction: protocol.DirectionStop}
	if !p.expect(expected) || !p.clock(now) {
		return stop
	}
	defer func() { p.lastUpdate = now }()
	if !c.Allowed || !validDir(c.Direction) || c.Direction == protocol.DirectionStop && !c.PhysicalNeutral || c.PhysicalNeutral && c.Direction != protocol.DirectionStop {
		p.interrupt()
		return stop
	}
	if !p.lastUpdate.IsZero() && now.Sub(p.lastUpdate) > 2*StepDuration {
		p.interrupt()
	}
	if c.PhysicalNeutral {
		// Physical neutral is the sole way to clear the modal/focus/epoch latch.
		// It does not itself create movement or fresh server authority.
		p.clearMotion()
		p.needNeutral = false
		p.waitBoundary = false
		p.budgetWait = false
		if p.intent.Direction != protocol.DirectionStop {
			p.newEdge(protocol.DirectionStop, now, sweep)
		}
		return p.intent
	}
	if p.needNeutral {
		return stop
	}
	edge := p.intent.Direction != c.Direction || p.intent.ID == 0
	// Remember the previous scheduled boundary so the next ordinary leg
	// stays at 20Hz despite 60Hz Update quantization. No multi-step catchup.
	nextAt := now
	if !p.leg.start.IsZero() && !now.Before(p.leg.end) {
		nextAt = p.leg.end
	}
	if p.active && !p.retireCompleted(now) {
		return stop
	}
	if edge {
		if !p.newEdge(c.Direction, now, sweep) {
			return stop
		}
		nextAt = now
	}
	if !p.fresh(now) {
		p.interrupt()
		return stop
	}
	b := p.anchor.Boundary
	if p.needFresh || !b.Verified || p.waitBoundary || b.Disposition != Idle && b.Disposition != Moved && !(b.Disposition == Blocked && (edge || p.active)) {
		return p.intent
	}
	if !p.active {
		p.active = true
		p.sim = p.anchor.Position
		nextAt = now
	}
	if !p.leg.start.IsZero() || p.blocked {
		return p.intent
	}
	p.plan(nextAt, sweep)
	return p.intent
}
