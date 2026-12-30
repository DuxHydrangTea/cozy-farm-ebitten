//go:build !js

package desktop

import (
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// One actual scene draw's presentation and its exact independently consumed
// private pair. Used only to avoid discontinuities between two legal render
// paths, never as authority or to revive a hard-interrupted predictor.
type mmoFarmDisplayHandoff struct {
	have, private, entering               bool
	scope                                 prediction.Scope
	last                                  prediction.Visual
	pair                                  client.FarmPredictionObservation
	at                                    time.Time
	socket                                *client.FarmSocket
	session                               uint64
	state                                 *r.State // exact previously displayed snapshot, not collision authority
	checkpointStarted, checkpointSettling time.Time
	checkpointRevision                    int64
	checkpointState                       *r.State // exact newly installed geometry during settlement
}

func (h *mmoFarmDisplayHandoff) reset() { *h = mmoFarmDisplayHandoff{} }

func displayPairFollows(prev, next client.FarmPredictionObservation) bool {
	if prev.Lease != next.Lease {
		return false
	}
	if next.Pose.ServerTick == prev.Pose.ServerTick {
		return next.Pose == prev.Pose && next.Self == prev.Self && next.Received.Equal(prev.Received) && next.SentThrough == prev.SentThrough
	}
	return next.Pose.ServerTick > prev.Pose.ServerTick && next.Received.After(prev.Received) &&
		next.Self.Follows(prev.Self) && next.Self.ActorStep > prev.Self.ActorStep &&
		next.Self.ActorStep-prev.Self.ActorStep <= next.Pose.ServerTick-prev.Pose.ServerTick
}

// Smooth only a *proven*, same-axis, small discontinuity. When transitioning
// to authoritative fallback, the previous displayed feet may be retained
// only if authority has caught them; otherwise snap to current (not the
// additionally 100ms-delayed legacy sample). The predictor's neutral latch
// and all gameplay proofs remain exactly as before.
func (h *mmoFarmDisplayHandoff) apply(m *mmoMovementUI, scope prediction.Scope, pair client.FarmPredictionObservation, v prediction.Visual, private bool, now time.Time, sweep prediction.Sweep) prediction.Visual {
	auth := world.Vec{X: pair.Pose.X, Y: pair.Pose.Y}
	authorityOK := pair.Self.Gate == protocol.MovementReady && !pair.Received.IsZero() &&
		!now.Before(pair.Received) && now.Sub(pair.Received) < prediction.MaxHorizon
	if !authorityOK {
		h.reset()
		return v
	}
	continuity := h.have && h.scope == scope && !now.Before(h.at) && now.Sub(h.at) < prediction.MaxHorizon &&
		displayPairFollows(h.pair, pair)
	entering := false
	if continuity {
		oldAuth := world.Vec{X: h.pair.Pose.X, Y: h.pair.Pose.Y}
		dir := v.Facing
		// Only preserve an old displayed position across an observed
		// healthy same-axis movement. A turn/teleport/revision/lease
		// change or invalid collision is not visually concealed.
		aligned := softDirection(dir) && (pair.Self.EffectiveDirection == dir || pair.Self.EffectiveDirection == protocol.DirectionStop) &&
			softAuthorityEdge(dir, oldAuth, auth, h.pair.Self.ActorStep, pair.Self.ActorStep, sweep) &&
			softAligned(dir, auth, h.last.Position) && softBound(auth, h.last.Position, sweep)
		if !private && h.private && aligned && dir == h.last.Facing &&
			softAxis(dir, v.Position) < softAxis(dir, h.last.Position) {
			from := h.last.Position
			// No private lead is retained on this authoritative-only
			// branch, including on a hard-neutral interruption.
			if softAxis(dir, from) > softAxis(dir, auth) {
				from = auth
			}
			m.from, m.to, m.at = from, auth, now
			v.Position = from
		} else if private && v.Moving && aligned && (!h.private || !h.last.Moving || h.entering) &&
			softAligned(dir, h.last.Position, v.Position) && softBound(auth, v.Position, sweep) && sweep(h.last.Position, v.Position) {
			// No extrapolation: move toward the already-approved
			// private sample, at most two nominal display steps.
			delta := v.Position.Sub(h.last.Position)
			distance := math.Sqrt(world.Dist2(h.last.Position, v.Position))
			maxAdvance := math.Min(prediction.StepPixels, 210*now.Sub(h.at).Seconds())
			if distance > maxAdvance+1e-6 {
				p := h.last.Position
				if maxAdvance > 0 {
					p = p.Add(delta.Scale(maxAdvance / distance))
				}
				if softBound(auth, p, sweep) && sweep(h.last.Position, p) {
					v.Position, entering = p, true
				}
			}
		}
	}
	// The current pair is exact and healthy. Inputs are irrelevant to
	// render handoffs and should never be retained as a second ledger.
	pair.Inputs = client.MovementInputHistory{}
	*h = mmoFarmDisplayHandoff{have: true, private: private, entering: entering, scope: scope, last: v, pair: pair, at: now}
	return v
}

// The hold is from the FIRST mismatch, never from a repeated/new pose or
// GET retry. Settlement gets its own fixed bound only after matching new
// geometry arrives. This is rendering only, not permission to predict.
type mmoFarmCheckpointView struct {
	pendingOld bool
	state      *r.State
	sweep      prediction.Sweep // nil until exact matching new geometry is installed
}

func (h *mmoFarmDisplayHandoff) checkpointActive() bool { return !h.checkpointStarted.IsZero() }

func (h *mmoFarmDisplayHandoff) checkpointSnap(m *mmoMovementUI, pair client.FarmPredictionObservation, now time.Time) (prediction.Visual, bool) {
	auth := world.Vec{X: pair.Pose.X, Y: pair.Pose.Y}
	m.from, m.to, m.at = auth, auth, now
	h.reset()
	return prediction.Visual{Position: auth, Facing: pair.Pose.Facing, Moving: pair.Pose.Moving}, true
}

func (h *mmoFarmDisplayHandoff) checkpoint(m *mmoMovementUI, pair client.FarmPredictionObservation, now time.Time, socket *client.FarmSocket, session uint64, view mmoFarmCheckpointView) (prediction.Visual, bool) {
	if !h.have || !h.private || h.socket != socket || h.session != session ||
		h.scope.Generation != pair.Pose.Generation || h.scope.Revision >= pair.Pose.Revision ||
		!displayPairFollows(h.pair, pair) {
		return prediction.Visual{}, false
	}
	active := h.checkpointActive()
	if pair.Self.Gate != protocol.MovementReady || pair.Received.IsZero() || now.Before(pair.Received) ||
		now.Sub(pair.Received) >= prediction.MaxHorizon || now.Before(h.at) || now.Sub(h.at) >= prediction.MaxHorizon {
		if active {
			return h.checkpointSnap(m, pair, now)
		}
		return prediction.Visual{}, false
	}
	auth := world.Vec{X: pair.Pose.X, Y: pair.Pose.Y}
	dir := h.last.Facing
	if !softDirection(dir) || !softAligned(dir, auth, h.last.Position) || !softWithin(auth, h.last.Position) ||
		(pair.Self.EffectiveDirection != dir && pair.Self.EffectiveDirection != protocol.DirectionStop) {
		return h.checkpointSnap(m, pair, now)
	}
	if !active {
		// If authority already caught up, retain the original safe
		// current-pose handoff. Only the behind-authority witness needs
		// the old displayed feet held while a new snapshot arrives.
		if softAxis(dir, auth) >= softAxis(dir, h.last.Position) || (!view.pendingOld && view.sweep == nil) {
			return h.checkpointSnap(m, pair, now)
		}
		h.checkpointStarted, h.checkpointRevision = now, pair.Pose.Revision
		h.at = now
	}
	if pair.Pose.Revision != h.checkpointRevision || now.Before(h.checkpointStarted) {
		return h.checkpointSnap(m, pair, now)
	}
	if h.checkpointSettling.IsZero() {
		if now.Sub(h.checkpointStarted) >= prediction.MaxHorizon {
			return h.checkpointSnap(m, pair, now)
		}
		if view.pendingOld && view.sweep == nil {
			// Render exactly the old feet on the same old scene;
			// no stepping and no collision extrapolation using it.
			if view.state == nil || view.state != h.state {
				return h.checkpointSnap(m, pair, now)
			}
			pair.Inputs = client.MovementInputHistory{}
			h.pair, h.at = pair, now
			return prediction.Visual{Position: h.last.Position, Facing: dir}, true
		}
		if view.sweep == nil || view.state == nil || view.state == h.state || !softBound(auth, h.last.Position, view.sweep) {
			return h.checkpointSnap(m, pair, now)
		}
		h.checkpointSettling, h.checkpointState, h.at = now, view.state, now
	}
	// Every segment is checked again against precisely that installed new
	// geometry. Neither a new pose nor another refresh extends the deadline.
	if view.sweep == nil || view.state != h.checkpointState || now.Before(h.checkpointSettling) ||
		now.Sub(h.checkpointSettling) >= prediction.MaxHorizon || !softBound(auth, h.last.Position, view.sweep) {
		return h.checkpointSnap(m, pair, now)
	}
	delta := auth.Sub(h.last.Position)
	distance := math.Sqrt(world.Dist2(h.last.Position, auth))
	advance := math.Min(prediction.StepPixels, 210*now.Sub(h.at).Seconds())
	if distance <= advance+1e-6 {
		return h.checkpointSnap(m, pair, now)
	}
	pos := h.last.Position
	if advance > 0 {
		pos = pos.Add(delta.Scale(advance / distance))
		if !softBound(auth, pos, view.sweep) || !view.sweep(h.last.Position, pos) {
			return h.checkpointSnap(m, pair, now)
		}
	}
	pair.Inputs = client.MovementInputHistory{}
	h.pair, h.at, h.last.Position = pair, now, pos
	return prediction.Visual{Position: pos, Facing: dir}, true
}

// The existing revision read remains authoritative and pending. Require
// the consumed current transport pair, live same lease/owner/scene, and
// either the movement refresh in flight or its new loaded revision.
func (g *mmoShell) farmCheckpointDisplayPair(now time.Time, focused bool, pair client.FarmPredictionObservation) bool {
	m, h := &g.movement, &g.movement.display
	owner := g.commandOwner()
	if !g.farmPredictionEnabled || !focused || g.inputFocusBlocked || g.farmNeutral || g.recovery.active ||
		!m.enabled || !m.hasPose || m.socket == nil || g.preview == nil || g.preview.s == nil ||
		g.preview.s.InTown() || g.preview.s.InInterior() || g.townBlocksFarm() || g.indoor.mode != "" ||
		g.helpBlocksInput() || g.farmMap.phase != "" || g.fishingLocked() || g.journal.ui.open ||
		g.journal.read != nil || g.building.open || g.building.review != nil || g.building.source != nil || g.building.specialSource != nil ||
		g.productive.open || g.shipping.open || g.shipping.armed || g.commands.busy || g.commands.retry != nil ||
		g.movement.opening || g.cadencePending() || g.cadenceVisualActive() || g.refillAnomalyLocked() || (g.pending != nil && !m.reading) ||
		g.auth.AccessToken == "" || g.loaded.Profile.Account != g.auth.Account || owner.account == "" || owner.farm == "" ||
		g.loaded.Profile.FarmID != owner.farm || g.loaded.Farm.FarmID != owner.farm ||
		!h.have || !h.private || h.scope.Revision >= pair.Pose.Revision || pair.Pose != m.pose ||
		g.loaded.Farm.Revision > pair.Pose.Revision || (!m.reading && g.loaded.Farm.Revision != pair.Pose.Revision && !h.checkpointActive()) {
		return false
	}
	l, ok := m.socket.CadenceLease()
	if !ok || l != pair.Lease || l.AccountID != owner.account || l.FarmID != owner.farm || l.Generation != pair.Pose.Generation {
		return false
	}
	// Validate the wire envelope against its confirmed revision, not the
	// old local collision geometry. This temporary value is only a DTO
	// validation parameter; it never becomes a predictor scope.
	wire := h.scope
	wire.Revision = pair.Pose.Revision
	_, ok = mmoFarmObservation(wire, pair)
	return ok && !pair.Received.After(now)
}

// A new private geometry enters through one confirmed authoritative draw.
// Never use a stale old core sample or delayed interpolation as that entry.
func (h *mmoFarmDisplayHandoff) revisionEntry(m *mmoMovementUI, scope prediction.Scope, pair client.FarmPredictionObservation, now time.Time, sweep prediction.Sweep) (prediction.Visual, bool) {
	auth := world.Vec{X: pair.Pose.X, Y: pair.Pose.Y}
	_, exact := mmoFarmObservation(scope, pair)
	if !exact || pair.Pose != m.pose || pair.Self.Gate != protocol.MovementReady || pair.Received.After(now) ||
		now.Sub(pair.Received) >= prediction.MaxHorizon || sweep == nil || !sweep(auth, auth) {
		return prediction.Visual{}, false
	}
	m.from, m.to, m.at = auth, auth, now
	h.reset()
	return prediction.Visual{Position: auth, Facing: pair.Pose.Facing, Moving: pair.Pose.Moving}, true
}

// Call only at the actual scene draw (or a test emulating that draw). HUD
// queries continue to use the already presented feet, not this state machine.
func (g *mmoShell) farmSceneVisual(now time.Time, focused bool) (prediction.Visual, bool) {
	m, a := &g.movement, &g.movement.prediction
	h := &m.display
	pair := m.predictionConsumed
	if g.farmCheckpointDisplayPair(now, focused, pair) {
		view := mmoFarmCheckpointView{state: g.preview.s}
		view.pendingOld = m.reading && g.loaded.Farm.Revision == h.scope.Revision && view.state == h.state
		if g.loaded.Farm.Revision == pair.Pose.Revision && g.farmPredictionAllowed(focused) {
			if ctx, ok := g.farmPredictionContext(); ok {
				view.sweep = ctx.state.FarmSweepClear
			}
		}
		if current, ok := h.checkpoint(m, pair, now, m.socket, g.sessionEpoch, view); ok {
			return current, false
		}
	}
	// Never revive a hold after scope, focus, or proof is lost.
	if h.checkpointActive() {
		h.reset()
	}
	v, private := g.farmRenderVisualFocused(now, focused)
	if !g.farmPredictionAllowed(focused) {
		a.rebindPresentation = false
		h.reset()
		return v, private
	}
	ctx, live := g.farmPredictionContext()
	if !live || a.context != ctx || pair.Pose != m.pose || pair.Lease != ctx.lease {
		h.reset()
		return v, private
	}
	if _, ok := mmoFarmObservation(a.scope, pair); !ok {
		h.reset()
		return v, private
	}
	// The existing checkpoint hold/settle above still owns any actually
	// displayed old feet. Once that finishes, enter the new private scope
	// from one exact authoritative draw, not from an old predicted sample
	// or the delayed legacy interpolator. Subsequent draws use the usual
	// bounded display-entry easing.
	if a.rebindPresentation {
		a.rebindPresentation = false
		if entry, ok := h.revisionEntry(m, a.scope, pair, now, ctx.state.FarmSweepClear); ok {
			v, private = entry, false
		}
	}
	v = h.apply(m, a.scope, pair, v, private, now, ctx.state.FarmSweepClear)
	h.socket, h.session, h.state = m.socket, g.sessionEpoch, ctx.state
	// The soft bridge must remember the feet actually drawn, not an
	// unclamped private candidate hidden by entry easing.
	if private && a.soft.have && !a.stop.ready {
		a.soft.last, a.soft.sampled = v, now
	}
	return v, private
}
