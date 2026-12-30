//go:build !js

package desktop

import (
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Waiting is presentation-only: preserve a bounded old ledger for an exact
// revision rebind, but never sample/advance it on stale collision geometry.
type mmoFarmRevisionWait struct {
	started   time.Time
	revision  int64
	direction protocol.Direction
	pair      client.FarmPredictionObservation
}

func (a *mmoFarmPrediction) bridgeRevision(c mmoFarmPredictionContext, actual client.FarmPose, raw, consumed client.FarmPredictionObservation,
	frame int, now time.Time, direction protocol.Direction, installed bool) (waiting, rebound bool) {
	old := a.context
	status := a.core.Status()
	if !old.valid() || !c.valid() || old.owner != c.owner || old.session != c.session || old.socket != c.socket ||
		old.lease != c.lease || old.registry != c.registry || c.revision < old.revision ||
		!a.haveWire || !a.haveFrame || frame != a.lastFrame+1 || now.Before(a.lastUpdate) ||
		now.Sub(a.lastUpdate) > 2*prediction.StepDuration || !status.Active || status.NeedsFresh ||
		status.NeedsNeutral || status.SoftWaiting || !softDirection(direction) ||
		a.lastWire.Self.Gate != protocol.MovementReady || a.lastWire.Self.EffectiveDirection != direction ||
		now.Before(a.lastWire.Received) || now.Sub(a.lastWire.Received) >= prediction.MaxHorizon {
		return false, false
	}
	// The already consumed public/private pair is the only authoritative
	// observation at this Update. If a later raw frame won the mailbox race,
	// both must prove the same newer revision and healthy held direction.
	pair := raw
	if pair.Pose != actual {
		pair = consumed
		if pair.Pose != actual || !displayPairFollows(pair, raw) || raw.Pose.Revision != pair.Pose.Revision ||
			raw.Self.Gate != protocol.MovementReady || raw.Self.EffectiveDirection != direction || raw.Received.After(now) {
			return false, false
		}
	}
	if pair.Lease != c.lease || pair.Pose.Generation != old.lease.Generation ||
		pair.Pose.Revision <= old.revision || pair.Pose.Revision < c.revision ||
		pair.Self.Gate != protocol.MovementReady || pair.Self.EffectiveDirection != direction ||
		!pair.Pose.Moving || pair.Received.After(now) || now.Sub(pair.Received) >= prediction.MaxHorizon {
		return false, false
	}
	scope := a.scope
	if scope.Geometry == math.MaxUint64 {
		return false, false
	}
	scope.Revision, scope.Geometry = pair.Pose.Revision, scope.Geometry+1
	o, ok := mmoFarmObservation(scope, pair)
	if !ok {
		return false, false
	}
	w := &a.revisionWait
	if w.started.IsZero() {
		if c.revision != old.revision || c.state != old.state ||
			!displayPairFollows(a.lastWire, pair) || pair.Pose.ServerTick <= a.lastWire.Pose.ServerTick {
			return false, false
		}
		*w = mmoFarmRevisionWait{started: now, revision: pair.Pose.Revision, direction: direction}
	} else if now.Before(w.started) || now.Sub(w.started) >= prediction.MaxHorizon ||
		w.revision != pair.Pose.Revision || w.direction != direction || !displayPairFollows(w.pair, pair) {
		return false, false
	}
	if c.revision == old.revision {
		if c.state != old.state {
			return false, false
		}
		pair.Inputs = client.MovementInputHistory{}
		w.pair = pair
		a.drawReady = false
		a.soft.reset()
		a.stop.reset()
		a.lastFrame, a.lastUpdate = frame, now
		return true, false
	}
	if !installed || c.revision != w.revision || c.state == old.state ||
		!a.core.RebindRevision(scope, o, now, c.state.FarmSweepClear) {
		return false, false
	}
	a.context, a.scope, a.lastWire = c, scope, pair
	a.revisionWait = mmoFarmRevisionWait{}
	a.rebindPresentation = true
	a.soft.reset()
	a.stop.reset()
	a.drawReady = false
	// advancePaired executes the ordinary current-frame gate/Advance next.
	return false, true
}
