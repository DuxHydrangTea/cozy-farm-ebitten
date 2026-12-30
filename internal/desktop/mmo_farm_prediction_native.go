//go:build !js

package desktop

import (
	"math"
	"time"

	rc "cozyfarm.local/golang/content/river"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Local scope is assembled independently from the arriving private frame.
// A snapshot pointer change is conservatively a new geometry witness even
// at the same revision. Detached presentation copies never become this key.
type mmoFarmPredictionContext struct {
	owner    mmoCommandOwner
	session  uint64
	socket   *client.FarmSocket
	lease    client.CadenceLease
	state    *r.State
	registry *rc.Registry
	revision int64
}

func (c mmoFarmPredictionContext) valid() bool {
	return c.socket != nil && c.state != nil && c.registry != nil && c.registry == rc.Active() && !c.state.InTown() && !c.state.InInterior() &&
		c.owner.account != "" && c.owner.farm != "" && c.lease.AccountID == c.owner.account && c.lease.FarmID == c.owner.farm &&
		c.lease.Connection != 0 && c.lease.Generation != 0 && c.revision >= 0
}

type mmoFarmBinding struct {
	epoch, intent uint64 // local correlation only, never a wire field
}

// One Update-thread-owned visual predictor. Nothing here is a command or
// stop/lease witness. In particular, do not use scope or Sample to admit a
// movement, action, reach test, mode transition, fishing, or durable save.
type mmoFarmPrediction struct {
	core         prediction.Predictor
	context      mmoFarmPredictionContext
	scope        prediction.Scope
	bindingEpoch uint64
	lastSocket   *client.FarmSocket // retains receipt barrier through temporary loss of negotiated evidence
	// A fresh validated frame after a modal/focus/snapshot barrier is
	// required, not just a re-read of the same packet.
	notBefore          time.Time
	lastWire           client.FarmPredictionObservation
	haveWire           bool
	lastFrame          int
	lastUpdate         time.Time
	revisionWait       mmoFarmRevisionWait
	revisionReject     string // local test/QA diagnostic; never a gate
	rebindPresentation bool   // new scope enters only via an actual authoritative draw
	haveFrame          bool
	drawReady          bool
	soft               mmoSoftPresentation
	stop               mmoFarmStopPresentation

	// Last actual Draw marker; animation phase is shared by both paths.
	renderedFrame int
	rendered      bool
}

func (a *mmoFarmPrediction) retire(now time.Time) {
	epoch := a.bindingEpoch // retain across reuse of the same live socket
	rendered, renderedFrame, lastSocket, revisionReject := a.rendered, a.renderedFrame, a.lastSocket, a.revisionReject
	if a.context.socket != nil {
		lastSocket = a.context.socket
	}
	*a = mmoFarmPrediction{bindingEpoch: epoch, notBefore: now, rendered: rendered, renderedFrame: renderedFrame, lastSocket: lastSocket, revisionReject: revisionReject}
	a.core.Reset()
}

func (a *mmoFarmPrediction) rebind(c mmoFarmPredictionContext, now time.Time) bool {
	if !c.valid() {
		a.retire(now)
		return false
	}
	if a.context != c {
		// A genuinely new connection may offer its own already-received
		// fresh pose. For a changed installed snapshot on the SAME socket,
		// require a newer receipt after the local geometry handoff.
		sameSocket := a.context.socket == c.socket || a.lastSocket == c.socket
		a.retire(now)
		if a.bindingEpoch == math.MaxUint64 {
			return false
		}
		a.bindingEpoch++
		a.context = c
		a.lastSocket = c.socket
		a.scope = prediction.Scope{Epoch: a.bindingEpoch, Geometry: a.bindingEpoch, Generation: c.lease.Generation, Revision: c.revision, Mode: prediction.Farm}
		if !sameSocket {
			a.notBefore = time.Time{}
		}
	}
	return true
}

func (a *mmoFarmPrediction) interrupt(now time.Time) {
	a.revisionWait = mmoFarmRevisionWait{}
	a.rebindPresentation = false
	a.drawReady = false
	a.soft.reset()
	a.stop.reset()
	a.notBefore = now
	if a.context.valid() {
		a.core.Advance(a.scope, now, prediction.Control{Direction: protocol.DirectionStop}, a.context.state.FarmSweepClear)
	}
}

// Map ONLY the negotiated private self boundary. ProcessedTick is the
// actual processed tick; EffectiveSinceTick is merely the last direction/
// disposition change time. Neither ActorStep nor seq is a movement count.
// The opening zero-ActorStep frame proves no processed step and is not
// promoted to an Idle anchor. Coverage deliberately remains unknown.
func mmoFarmObservation(scope prediction.Scope, raw client.FarmPredictionObservation) (prediction.Observation, bool) {
	p, s := raw.Pose, raw.Self
	o := prediction.Observation{Scope: scope, Tick: p.ServerTick, Received: raw.Received,
		Position: world.Vec{X: p.X, Y: p.Y}, Facing: p.Facing, Moving: p.Moving}
	if p.Type != "farm_pose" || p.Generation != scope.Generation || s.Generation != scope.Generation || p.Revision != scope.Revision ||
		p.AckSeq != s.AcceptedSeq || p.AckSeq > raw.SentThrough || raw.SentThrough > math.MaxInt64 ||
		!s.Valid(p.ServerTick, p.Moving) || raw.Received.IsZero() || s.ActorStep == 0 || s.ProcessedTick != p.ServerTick {
		return o, false
	}
	b := prediction.Boundary{Verified: true, AcceptedSeq: s.AcceptedSeq, EffectiveSeq: s.ProcessedSeq,
		EffectiveTick: s.ProcessedTick, SentThrough: raw.SentThrough, EffectiveDirection: s.EffectiveDirection}
	switch s.Gate {
	case protocol.MovementReady:
		if s.EffectiveDirection == protocol.DirectionStop {
			b.Disposition = prediction.Idle
		} else {
			b.Disposition = prediction.Moved
		}
	case protocol.MovementBlocked:
		b.Disposition = prediction.Blocked
	case protocol.MovementBusy:
		b.Disposition = prediction.Busy
	case protocol.MovementTimeout:
		b.Disposition = prediction.TimedOut
	case protocol.MovementSuspended:
		b.Disposition = prediction.Suspended
	default:
		return o, false
	}
	o.Boundary = b
	return o, true
}

// Only exact, successfully completed writes of the CURRENT binding epoch
// can correlate a local edge. Do not bind coalesced, unbound, old-epoch,
// in-flight or mismatched same-direction inputs. ACK-before-Write-return
// remains unbound at that observation; the ring may prove the first send
// for a later observation. The receive-time SentThrough isn't inferred from
// this later writer history; it is frozen by the verified transport.
func (a *mmoFarmPrediction) recordSent(raw client.FarmPredictionObservation) {
	if raw.Inputs.Count < 0 || raw.Inputs.Count > len(raw.Inputs.Samples) {
		return
	}
	for _, w := range raw.Inputs.Samples[:raw.Inputs.Count] {
		if w.BindingEpoch != a.bindingEpoch || w.IntentID == 0 || w.Seq > raw.SentThrough ||
			w.SentAt.IsZero() || w.CompletedAt.IsZero() || w.CompletedAt.Before(w.SentAt) || w.CompletedAt.After(raw.Received) {
			continue
		}
		a.core.RecordSent(prediction.Sent{Scope: a.scope, IntentID: w.IntentID, Sequence: w.Seq, Direction: w.Direction})
	}
}

// A matching independently accepted LatestPose is required; the private
// envelope never replaces that pose. Missing/legacy or wrong scope use the
// previous presentation path and send the same actual direction unbound.
func (a *mmoFarmPrediction) advance(c mmoFarmPredictionContext, actual client.FarmPose,
	raw client.FarmPredictionObservation, negotiated bool, frame int, now time.Time, ctl prediction.Control) mmoFarmBinding {
	// Tests and callers without a captured pair can only prove the exact
	// previously consumed observation, never an intervening public pose.
	return a.advancePaired(c, actual, raw, a.lastWire, negotiated, frame, now, ctl)
}

func (a *mmoFarmPrediction) advancePaired(c mmoFarmPredictionContext, actual client.FarmPose,
	raw, consumed client.FarmPredictionObservation, negotiated bool, frame int, now time.Time, ctl prediction.Control) mmoFarmBinding {
	a.drawReady = false
	if !negotiated || !a.rebind(c, now) {
		a.retire(now)
		return mmoFarmBinding{}
	}
	// Capture the actual last drawn feet before a physical Stop clears the
	// active movement presentation. Hard gates and invalid pairs below
	// still discard the handoff rather than preserving an old projection.
	neutral := ctl.PhysicalNeutral && ctl.Direction == protocol.DirectionStop
	wasActive, last, sampled, had := a.core.Status().Active, a.soft.last, a.soft.sampled, a.soft.have
	prevWire := a.lastWire
	if !neutral {
		a.stop.reset()
	}
	a.soft.begin(ctl.Direction)
	gap := a.haveFrame && frame != a.lastFrame+1
	a.lastFrame, a.haveFrame = frame, true
	a.lastUpdate = now
	if gap || !ctl.Allowed || raw.Lease != c.lease || raw.Received.After(now) {
		a.interrupt(now)
		return mmoFarmBinding{}
	}
	if raw.Pose != actual {
		a.stop.reset()
		// Only a strictly newer, verified observation of this same live,
		// already-established scope can be an ordinary mailbox race.
		// Suppress this Draw and do not install or renew either anchor.
		// Never relax the hard gate for invalid identities or direction.
		_, valid := mmoFarmObservation(a.scope, raw)
		_, consumedValid := mmoFarmObservation(a.scope, consumed)
		prev := a.lastWire
		// The public farm pose omits the server gate. An intervening
		// timeout/blocked/skipped frame cannot be retrospectively certified
		// by a newer ready frame. Require its exact atomic private pair.
		consumedFollows := consumed.Pose.ServerTick == prev.Pose.ServerTick &&
			consumed.Pose == prev.Pose && consumed.Self == prev.Self &&
			consumed.Received.Equal(prev.Received) && consumed.SentThrough == prev.SentThrough ||
			consumed.Pose.ServerTick > prev.Pose.ServerTick &&
				consumed.Received.After(prev.Received) && consumed.Self.Follows(prev.Self) &&
				consumed.Self.ActorStep > prev.Self.ActorStep &&
				consumed.Self.ActorStep-prev.Self.ActorStep <= consumed.Pose.ServerTick-prev.Pose.ServerTick
		if a.haveWire && valid && consumedValid && consumedFollows &&
			prev.Self.Gate == protocol.MovementReady &&
			consumed.Lease == c.lease && consumed.Pose == actual &&
			consumed.Self.Gate == protocol.MovementReady && !consumed.Received.After(now) &&
			raw.Self.Gate == protocol.MovementReady &&
			raw.Pose.ServerTick > actual.ServerTick && raw.Pose.AckSeq >= actual.AckSeq &&
			raw.Received.After(consumed.Received) && raw.Self.Follows(consumed.Self) &&
			raw.Self.ActorStep > consumed.Self.ActorStep &&
			raw.Self.ActorStep-consumed.Self.ActorStep <= raw.Pose.ServerTick-actual.ServerTick &&
			now.Sub(prev.Received) < prediction.MaxHorizon {
			if ctl.PhysicalNeutral && ctl.Direction == protocol.DirectionStop {
				a.core.Advance(a.scope, now, ctl, c.state.FarmSweepClear)
			} else if st := a.core.Status(); !st.NeedsNeutral && !st.NeedsFresh &&
				(consumed.Self.EffectiveDirection == ctl.Direction || consumed.Self.EffectiveDirection == protocol.DirectionStop) &&
				(raw.Self.EffectiveDirection == ctl.Direction || raw.Self.EffectiveDirection == protocol.DirectionStop) {
				auth, newest := world.Vec{X: actual.X, Y: actual.Y}, world.Vec{X: raw.Pose.X, Y: raw.Pose.Y}
				if a.soft.proveMotion(auth, newest, consumed.Self.ActorStep, raw.Self.ActorStep, c.state.FarmSweepClear) {
					a.drawReady = a.soft.prepare(now, auth, newest, prev.Received, true, c.state.FarmSweepClear)
				}
			}
			return mmoFarmBinding{}
		}
		a.interrupt(now)
		return mmoFarmBinding{}
	}
	// A locked Update cannot be laundered by re-reading a packet which
	// predates the barrier. Genuine key-neutral may release the local
	// neutral latch while waiting for a fresh observation.
	if !a.notBefore.IsZero() && !raw.Received.After(a.notBefore) {
		if ctl.PhysicalNeutral && ctl.Direction == protocol.DirectionStop {
			a.core.Advance(a.scope, now, ctl, c.state.FarmSweepClear)
		}
		return mmoFarmBinding{}
	}
	o, verified := mmoFarmObservation(a.scope, raw)
	if !verified {
		// Opening idle has no processed step; preserve genuine neutral,
		// but do not start a leg or manufacture an effective tick.
		if raw.Self.ActorStep == 0 && ctl.PhysicalNeutral && ctl.Direction == protocol.DirectionStop {
			a.core.Advance(a.scope, now, ctl, c.state.FarmSweepClear)
		} else {
			a.interrupt(now)
		}
		return mmoFarmBinding{}
	}
	// Reject reordered/same-tick mutated evidence defensively; these
	// must not renew freshness. Re-reading the identical atomic frame
	// is normal and never becomes a new observation.
	if a.haveWire {
		prev := a.lastWire
		if raw.Pose.ServerTick < prev.Pose.ServerTick || raw.Received.Before(prev.Received) ||
			raw.Pose.ServerTick == prev.Pose.ServerTick && (raw.Pose != prev.Pose || raw.Self != prev.Self || raw.SentThrough != prev.SentThrough || !raw.Received.Equal(prev.Received)) {
			a.interrupt(now)
			return mmoFarmBinding{}
		}
		if raw.Pose.ServerTick > prev.Pose.ServerTick &&
			(!raw.Self.Follows(prev.Self) || raw.Self.ActorStep <= prev.Self.ActorStep ||
				raw.Self.ActorStep-prev.Self.ActorStep > raw.Pose.ServerTick-prev.Pose.ServerTick) {
			a.interrupt(now)
			return mmoFarmBinding{}
		}
	}
	// Bind exact current edge before a new matching observation.
	a.recordSent(raw)
	if !a.haveWire || raw.Pose.ServerTick > a.lastWire.Pose.ServerTick {
		if !a.core.Observe(a.scope, o, now, c.state.FarmSweepClear) {
			a.interrupt(now)
			return mmoFarmBinding{}
		}
		a.lastWire = raw
		a.haveWire = true
	}
	intent := a.core.Advance(a.scope, now, ctl, c.state.FarmSweepClear)
	st := a.core.Status()
	if neutral && !st.NeedsFresh && !st.NeedsNeutral && raw.Self.Gate == protocol.MovementReady {
		if wasActive && had && prevWire.Self.Gate == protocol.MovementReady {
			a.stop.begin(last, sampled, now, world.Vec{X: prevWire.Pose.X, Y: prevWire.Pose.Y}, prevWire.Self.ActorStep, prevWire.Received, prevWire.Self.EffectiveDirection, c.state.FarmSweepClear)
		}
		a.stop.advance(now, o.Position, raw.Self.ActorStep, raw.Received, raw.Self.EffectiveDirection, c.state.FarmSweepClear)
	} else {
		a.stop.reset()
	}
	if st.NeedsNeutral || st.NeedsFresh || raw.Self.Gate != protocol.MovementReady || raw.Self.EffectiveDirection != ctl.Direction && raw.Self.EffectiveDirection != protocol.DirectionStop {
		a.soft.reset()
	} else if a.soft.proveMotion(o.Position, o.Position, raw.Self.ActorStep, raw.Self.ActorStep, c.state.FarmSweepClear) {
		if st.SoftWaiting || a.soft.paused {
			a.soft.prepare(now, o.Position, o.Position, raw.Received, st.SoftWaiting, c.state.FarmSweepClear)
		} else if st.Active {
			a.soft.armRebase(now, o.Position, o.Position, raw.Received, c.state.FarmSweepClear)
		}
	}
	a.drawReady = true
	// A returned intent never selects the outgoing direction. It supplies
	// correlation only when equal to the pre-existing physical/gated input.
	if intent.ID != 0 && intent.Direction == ctl.Direction && ctl.Direction != protocol.DirectionStop {
		return mmoFarmBinding{epoch: a.bindingEpoch, intent: intent.ID}
	}
	return mmoFarmBinding{}
}

// Draw may never plan a leg, mutate the owner, or consult guessed collision.
func (a *mmoFarmPrediction) sample(c mmoFarmPredictionContext, frame int, now time.Time, allowed bool) (prediction.Visual, bool) {
	if !allowed || !a.drawReady || c != a.context || !c.valid() || !a.haveFrame || a.lastFrame != frame {
		a.soft.reset()
		a.stop.reset()
		return prediction.Visual{}, false
	}
	if a.stop.ready {
		if v, ok := a.stop.sample(now, c.state.FarmSweepClear); ok {
			return v, true
		}
	}
	v, ok := a.core.Sample(a.scope, now, c.state.FarmSweepClear)
	return a.soft.sample(now, v, ok, c.state.FarmSweepClear)
}

func (g *mmoShell) farmPredictionInstalledContext() (mmoFarmPredictionContext, bool) {
	m := &g.movement
	owner := g.commandOwner()
	if !m.enabled || m.socket == nil || !m.hasPose || g.auth.AccessToken == "" || g.preview == nil || g.preview.s == nil ||
		g.townBlocksFarm() || g.indoor.mode != "" || !g.hasRevision || g.loaded.Farm.Revision != g.lastRevision ||
		g.loaded.Farm.Revision < g.acknowledgedFloor[owner] || g.loaded.Farm.Revision < g.observedFloor[owner] ||
		g.loaded.Profile.Account != g.auth.Account || g.loaded.Profile.FarmID != owner.farm || g.loaded.Farm.FarmID != owner.farm {
		return mmoFarmPredictionContext{}, false
	}
	l, ok := m.socket.CadenceLease()
	c := mmoFarmPredictionContext{owner: owner, session: g.sessionEpoch, socket: m.socket, lease: l, state: g.preview.s, registry: rc.Active(), revision: g.loaded.Farm.Revision}
	return c, ok && c.valid() && m.pose.Generation == l.Generation
}

func (g *mmoShell) farmPredictionContext() (mmoFarmPredictionContext, bool) {
	c, ok := g.farmPredictionInstalledContext()
	return c, ok && g.movement.pose.Revision == c.revision
}

// Additional conservative *visual-only* gate. It must never replace
// farmInputDirection, alter its direction or lift one of its own blockers.
// Includes same-frame modal/cadence changes which happen AFTER movement
// Update, and modal paths which skip movement Update entirely.
func (g *mmoShell) farmPredictionBaseAllowed(focused bool) bool {
	_, unresolved := g.unresolved[g.commandOwner()]
	_, indoorUnresolved := g.indoorUnresolved()
	return g.farmPredictionEnabled && focused && !g.inputFocusBlocked && !g.farmNeutral && !g.helpBlocksInput() && !g.recovery.active &&
		g.farmMap.phase == "" && g.indoor.mode == "" && !g.townBlocksFarm() && !g.fishingLocked() &&
		!g.journal.ui.open && g.journal.read == nil && !g.building.open && g.building.review == nil && g.building.source == nil && g.building.specialSource == nil &&
		!g.productive.open && !g.shipping.open && !g.shipping.armed && !g.commands.busy && g.commands.retry == nil &&
		!g.movement.opening &&
		!g.cadencePending() && !g.cadenceVisualActive() && !g.refillAnomalyLocked() && !unresolved && !indoorUnresolved &&
		g.preview != nil && g.preview.s != nil && !g.preview.s.InTown() && !g.preview.s.InInterior()
}

func (g *mmoShell) farmPredictionAllowed(focused bool) bool {
	return g.farmPredictionBaseAllowed(focused) && g.pending == nil && !g.movement.reading
}

// Only the owned movement revision GET may suspend (not draw or advance)
// the old predictor. Every focus/modal/action gate remains identical.
func (g *mmoShell) farmPredictionRevisionWaitAllowed(focused bool) bool {
	m := &g.movement
	return m.revisionRebind && m.prediction.context.socket != nil && (m.pose.Revision > m.prediction.context.revision || !m.prediction.revisionWait.started.IsZero()) &&
		g.farmPredictionBaseAllowed(focused) && ((g.pending == nil && !g.movement.reading) ||
		(g.pending != nil && g.movement.reading && !g.pending.backgroundView))
}

// Pre-existing actual direction remains the sole writer input. Optional
// local intent IDs are stripped by the transport and are never wire fields.
func (g *mmoShell) writeFarmDirection(actual protocol.Direction, allowed, physicalNeutral bool, now time.Time, revisionWait bool) {
	m := &g.movement
	// Presentation-only copy of the actual writer intent, never read by authority.
	m.renderInput, m.renderInputFrame = actual, g.frame
	// The private capability may already be negotiated, but ordinary
	// clients retain the legacy visual path until explicitly opted in.
	if !g.farmPredictionEnabled {
		if m.prediction.context.socket != nil || m.prediction.soft.have || m.prediction.drawReady {
			m.prediction.retire(now)
		}
		m.socket.SetDirection(actual)
		return
	}
	raw, negotiated := m.socket.LatestFarmPrediction()
	// The read loop may publish between caller's timestamp and our atomic
	// copy. Use the real monotonic time after the read, never forge receipt
	// time or renew an anchor on a repeat frame.
	if sampled := time.Now(); sampled.After(now) {
		now = sampled
	}
	var c mmoFarmPredictionContext
	var live bool
	if negotiated {
		// Derive the expected identity independently of the observation.
		c, live = g.farmPredictionInstalledContext()
		full := live && m.pose.Revision == c.revision
		// A fresh actual physical direction still goes through the existing
		// transport; the suspended old projection is never sent/drawn.
		if live && m.revisionRebind && revisionWait {
			waiting, rebound := m.prediction.bridgeRevision(c, m.pose, raw, m.predictionConsumed, g.frame, now,
				actual, allowed && full)
			if waiting {
				if !m.socket.SetDirection(actual) {
					m.prediction.interrupt(now)
				}
				return
			}
			if rebound {
				full = true
			}
		}
		live = full
	}
	if !m.prediction.revisionWait.started.IsZero() {
		// Any exit from the waiting branch is either a proven rebind
		// (which consumed it) or an explicit hard interruption.
		if m.prediction.revisionReject == "" {
			m.prediction.revisionReject = "input-or-identity-gate"
		}
		m.prediction.interrupt(now)
	}
	if !live {
		c = mmoFarmPredictionContext{}
	}
	hint := m.prediction.advancePaired(c, m.pose, raw, m.predictionConsumed, negotiated, g.frame, now,
		prediction.Control{Allowed: allowed && live, PhysicalNeutral: physicalNeutral, Direction: actual})
	var sent bool
	// Buffer only actual gate-approved physical key edges. A synthesized
	// Stop (focus/modal/revision/command) keeps the original API, flushing
	// anything not yet reserved on the wire. No predictor direction is sent.
	if allowed && (!negotiated || live) && (actual != protocol.DirectionStop || physicalNeutral) {
		epoch := hint.epoch
		if negotiated && epoch == 0 {
			// Neutral/unbound samples carry only the local scope, not an
			// invented intent. A reset cancels any unsent previous-scope tap.
			epoch = m.prediction.bindingEpoch
		}
		sent = m.socket.SetPhysicalDirectionWithIntent(actual, epoch, hint.intent)
	} else if hint.epoch != 0 && hint.intent != 0 {
		sent = m.socket.SetDirectionWithIntent(actual, hint.epoch, hint.intent)
	} else {
		// Exact old client behavior for a non-negotiated/invalid frame.
		sent = m.socket.SetDirection(actual)
	}
	if !sent {
		m.prediction.interrupt(now)
	}
}

// Same immutable accepted pose/interpolation as before if the new private
// capability, exact identity, fresh observation or allowed gate is missing.
func (g *mmoShell) farmRenderVisual(now time.Time) (prediction.Visual, bool) {
	return g.farmRenderVisualFocused(now, e.IsFocused())
}

// The same render seam can be exercised by a headless focus witness. The
// native caller still uses the actual Ebitengine focus state.
func (g *mmoShell) farmRenderVisualFocused(now time.Time, focused bool) (prediction.Visual, bool) {
	m := &g.movement
	legacy := prediction.Visual{Position: m.visualAt(now), Facing: m.pose.Facing, Moving: m.pose.Moving}
	if !g.farmPredictionAllowed(focused) {
		m.prediction.soft.reset()
		m.prediction.stop.reset()
		return legacy, false
	}
	if !m.prediction.drawReady || (!m.prediction.core.Status().Active && !m.prediction.soft.ready && !m.prediction.stop.ready) {
		return legacy, false
	}
	ctx, ok := g.farmPredictionContext()
	if !ok {
		m.prediction.stop.reset()
		return legacy, false
	}
	if v, ok := m.prediction.sample(ctx, g.frame, now, true); ok {
		return v, true
	}
	return legacy, false
}
