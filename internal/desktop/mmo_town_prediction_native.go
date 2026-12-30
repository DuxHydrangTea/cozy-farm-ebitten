//go:build !js

package desktop

import (
	"context"
	"crypto/sha256"
	"math"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// An explicitly requested capability is never silently retried as V1 if the
// negotiated connection fails. Absence of an opt-in adapter leaves the prior
// fishing-capable or base connection unchanged.
func dialMMOTownMovement(ctx context.Context, a client.TownAPI, token string, joined protocol.JoinResponse, enabled bool) (*client.TownConnection, error) {
	if prediction, ok := a.(client.TownPredictionAPI); enabled && ok {
		return prediction.DialTownPrediction(ctx, token, joined)
	}
	if fishing, ok := a.(mmoTownFishingDialer); ok {
		return fishing.DialTownFishing(ctx, token, joined)
	}
	return a.DialTown(ctx, token, joined)
}

// Only Update owns the predictor and its immutable expected stream identity.
// This is not a second town state, no command may consult it. A connection's
// local ring is fresh at join, so bindingEpoch 1 is local to that exact ring;
// a rejoin replaces both. Interruptions retain the core's monotonically
// increasing local intent IDs; never Reset within a still-live ring.
type mmoTownPrediction struct {
	core                    prediction.Predictor
	scope                   prediction.Scope
	stream, sessionEpoch    uint64
	owner                   mmoCommandOwner
	authDigest              [32]byte
	actor, geometry         string
	lastUpdate, visualFrame int
	soft                    mmoSoftPresentation
}

// The scope is installed once from the independently validated join, exact
// live lease, and registry, not from a later asynchronous observation.
func (g *mmoShell) bindTownPrediction() {
	t := &g.town
	if !g.townPredictionEnabled || !t.hasFrame || !t.frame.HasPrediction || t.conn == nil {
		return
	}
	lease, ok := t.conn.FishingModeLease()
	geometry := rc.Active().Digest()
	if !ok || lease.TownGeneration == 0 || t.frame.Prediction.Generation != lease.TownGeneration ||
		t.frame.Generation != t.conn.Generation() || t.frame.Snapshot.ChannelID != t.joined.ChannelID ||
		t.frame.Self.PublicActorID != t.joined.PublicActorID || geometry == "" {
		return
	}
	t.prediction = mmoTownPrediction{
		scope:  prediction.Scope{Epoch: 1, Generation: lease.TownGeneration, Geometry: 1, Mode: prediction.Town, Channel: t.joined.ChannelID},
		stream: t.conn.Generation(), sessionEpoch: g.sessionEpoch, owner: g.commandOwner(),
		authDigest: sha256.Sum256([]byte(g.auth.AccessToken)), actor: t.joined.PublicActorID, geometry: geometry,
	}
}

// Compare with live owner/connection/content. An identity change cannot
// choose a new scope using an arriving packet; fall back until a valid join.
func (g *mmoShell) townPredictionLive() bool {
	t, p := &g.town, &g.town.prediction
	if !g.townPredictionEnabled || p.scope.Epoch == 0 || t.mode != "town" || t.conn == nil || !t.hasFrame ||
		g.auth.AccessToken == "" || g.commandOwner() != p.owner || g.sessionEpoch != p.sessionEpoch ||
		sha256.Sum256([]byte(g.auth.AccessToken)) != p.authDigest || rc.Active().Digest() != p.geometry ||
		t.joined.ChannelID != p.scope.Channel || t.joined.PublicActorID != p.actor ||
		t.conn.Generation() != p.stream || t.frame.Generation != p.stream {
		return false
	}
	lease, ok := t.conn.FishingModeLease()
	return ok && lease.TownGeneration == p.scope.Generation
}

// The old authority gates remain independent. Prediction has additional
// conservative gates; a visual fallback never blocks an existing wire send.
func (g *mmoShell) townPredictionAllowed() bool {
	t := &g.town
	return g.townPredictionLive() && t.panel != nil && !t.panel.open && !t.focusBlocked && !t.requireNeutral &&
		!g.inputFocusBlocked && !g.helpBlocksInput() && g.farmMap.phase == "" && !g.fishingLocked() &&
		!g.journal.ui.open && g.indoor.mode == "" && !g.recovery.active && g.pending == nil &&
		!g.commands.busy && g.commands.retry == nil && !g.cadencePending() && !g.cadenceVisualActive() &&
		!g.townMarket.open && g.townMarket.read == nil && !g.townShop.open && !g.productive.open && !g.shipping.open &&
		!g.building.open && g.preview != nil && g.preview.s != nil && !g.preview.debugCollision &&
		g.hasRevision && g.loaded.Profile.Account == g.auth.Account && g.loaded.Profile.FarmID == g.auth.FarmID &&
		g.loaded.Farm.FarmID == g.auth.FarmID && g.loaded.Farm.Revision == g.lastRevision &&
		g.loaded.Farm.Revision >= g.acknowledgedFloor[g.commandOwner()]
}

// Pair only the exact already-consumed public frame with its private self
// envelope. The latest mailbox can race ahead of Update: do not extrapolate
// from a different authoritative pose or stamp a receipt with Update time.
func (p *mmoTownPrediction) observation(f client.TownFrame, o client.TownPredictionObservation) (prediction.Observation, bool) {
	if !f.HasPrediction || f.Generation != p.stream || o.Generation != p.stream || o.Lease != p.scope.Generation ||
		o.ChannelID != p.scope.Channel || f.Snapshot.ChannelID != p.scope.Channel ||
		f.Self.PublicActorID != p.actor || o.Pose != f.Self || o.Self != f.Prediction ||
		f.Snapshot.Sequence != o.Sequence || f.Snapshot.ServerTick != o.ServerTick || f.Received != o.Received ||
		o.Self.Generation != p.scope.Generation || o.Self.AcceptedSeq > o.SentThrough ||
		!o.Self.Valid(o.ServerTick, o.Pose.Motion == protocol.MotionWalk) {
		return prediction.Observation{}, false
	}
	self := o.Self
	moving := o.Pose.Motion == protocol.MotionWalk
	b := prediction.Boundary{
		Verified: true, AcceptedSeq: self.AcceptedSeq, EffectiveSeq: self.ProcessedSeq,
		EffectiveTick: self.ProcessedTick, SentThrough: o.SentThrough,
		EffectiveDirection: self.EffectiveDirection,
	}
	// A global tick may advance while this actor's gate did not process
	// it. Initial zero-step anchor is similarly not a processed proof.
	// Preserve the real pose/motion in fallback; do not invent an idle tick.
	if self.ProcessedTick != o.ServerTick || self.ActorStep == 0 {
		b.Verified = false
		b.Disposition = prediction.Skipped
	} else {
		switch self.Gate {
		case protocol.MovementReady:
			if moving {
				b.Disposition = prediction.Moved
			} else {
				b.Disposition = prediction.Idle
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
			b.Verified = false
		}
	}
	return prediction.Observation{
		Scope: p.scope, Tick: o.ServerTick, Received: o.Received, Position: world.Vec{X: o.Pose.X, Y: o.Pose.Y},
		Facing: o.Pose.Facing, Moving: moving, Boundary: b,
	}, true
}

// Confirmed-write events in the bounded client ring are copied on Update.
// Ignore in-flight and unbound writes, all other local intent/stream epochs,
// and future completions. No local tick count or coverage proof is invented.
func (p *mmoTownPrediction) record(o client.TownPredictionObservation, now time.Time) {
	for _, sent := range o.Inputs.Samples[:min(max(0, o.Inputs.Count), len(o.Inputs.Samples))] {
		if sent.BindingEpoch != p.scope.Epoch || sent.CompletedAt.IsZero() || sent.SentAt.IsZero() ||
			sent.CompletedAt.Before(sent.SentAt) || sent.CompletedAt.After(now) {
			continue
		}
		p.core.RecordSent(prediction.Sent{
			Scope: p.scope, IntentID: sent.IntentID, Sequence: sent.Seq, Direction: sent.Direction,
		})
	}
}

func (p *mmoTownPrediction) interrupt(now time.Time) {
	p.visualFrame = 0
	p.soft.reset()
	p.core.Advance(p.scope, now, prediction.Control{}, r.TownSweepClear)
}

// This helper is deterministic and uses real town collision. The same
// production Update calls it before setting the existing pump direction.
// Its return is a local binding only, not the source of actual wire input.
func (p *mmoTownPrediction) advance(frame int, now time.Time, f client.TownFrame, o client.TownPredictionObservation,
	allowed bool, physical, actual protocol.Direction) prediction.Intent {
	return p.advancePhysical(frame, now, f, o, allowed, physical, actual, physical == protocol.DirectionStop)
}

func (p *mmoTownPrediction) advancePhysical(frame int, now time.Time, f client.TownFrame, o client.TownPredictionObservation,
	allowed bool, physical, actual protocol.Direction, physicalNeutral bool) prediction.Intent {
	p.visualFrame = 0
	p.soft.begin(actual)
	if physical != actual {
		p.soft.reset()
	}
	if p.lastUpdate != 0 && frame != p.lastUpdate+1 {
		// Help/fishing/journal/recovery can consume Update before normal
		// town movement. Do not revive an earlier sample after that modal.
		p.interrupt(now)
	}
	p.lastUpdate = frame
	obs, ok := p.observation(f, o)
	if !allowed {
		p.interrupt(now)
		return prediction.Intent{}
	}
	if !ok {
		// The mailbox can advance after this Update consumes its public
		// frame. Recognize only a valid, strictly newer observation of the
		// same stream/lease and already-proven ready actor. No anchor is
		// installed, no freshness is renewed, and this Draw uses fallback.
		if f.HasPrediction && f.Generation == p.stream && o.Generation == p.stream &&
			o.Lease == p.scope.Generation && f.Prediction.Generation == p.scope.Generation &&
			o.ChannelID == p.scope.Channel && f.Snapshot.ChannelID == p.scope.Channel &&
			f.Self.PublicActorID == p.actor && o.Pose.PublicActorID == p.actor &&
			f.Prediction.Gate == protocol.MovementReady && f.Prediction.ActorStep > 0 &&
			f.Prediction.ProcessedTick == f.Snapshot.ServerTick &&
			f.Prediction.Valid(f.Snapshot.ServerTick, f.Self.Motion == protocol.MotionWalk) &&
			o.Sequence > f.Snapshot.Sequence && o.ServerTick >= f.Snapshot.ServerTick &&
			o.Received.After(f.Received) && !o.Received.After(now) &&
			!f.Received.IsZero() && !f.Received.After(now) && now.Sub(f.Received) < prediction.MaxHorizon &&
			o.Self.Generation == p.scope.Generation && o.Self.AcceptedSeq <= o.SentThrough &&
			o.Self.Gate == protocol.MovementReady && o.Self.ActorStep > 0 &&
			o.Self.ProcessedTick == o.ServerTick &&
			o.Self.Valid(o.ServerTick, o.Pose.Motion == protocol.MotionWalk) &&
			o.Self.Follows(f.Prediction) {
			if physicalNeutral && physical == protocol.DirectionStop && actual == protocol.DirectionStop {
				p.core.Advance(p.scope, now, prediction.Control{Allowed: true, PhysicalNeutral: true, Direction: actual}, r.TownSweepClear)
			} else if st := p.core.Status(); !st.NeedsNeutral && !st.NeedsFresh && physical == actual &&
				(f.Prediction.EffectiveDirection == actual || f.Prediction.EffectiveDirection == protocol.DirectionStop) &&
				(o.Self.EffectiveDirection == actual || o.Self.EffectiveDirection == protocol.DirectionStop) {
				auth, newest := world.Vec{X: f.Self.X, Y: f.Self.Y}, world.Vec{X: o.Pose.X, Y: o.Pose.Y}
				if p.soft.proveMotion(auth, newest, f.Prediction.ActorStep, o.Self.ActorStep, r.TownSweepClear) &&
					p.soft.prepare(now, auth, newest, f.Received, true, r.TownSweepClear) {
					p.visualFrame = frame
				}
			}
			return prediction.Intent{}
		}
		p.interrupt(now)
		return prediction.Intent{}
	}
	p.record(o, now)
	p.core.Observe(p.scope, obs, now, r.TownSweepClear)
	intent := p.core.Advance(p.scope, now, prediction.Control{
		Allowed: true, PhysicalNeutral: physicalNeutral && physical == protocol.DirectionStop, Direction: actual,
	}, r.TownSweepClear)
	st := p.core.Status()
	if st.NeedsNeutral || st.NeedsFresh || !obs.Boundary.Verified || o.Self.Gate != protocol.MovementReady || physical != actual || o.Self.EffectiveDirection != actual && o.Self.EffectiveDirection != protocol.DirectionStop {
		p.soft.reset()
	} else if p.soft.proveMotion(obs.Position, obs.Position, o.Self.ActorStep, o.Self.ActorStep, r.TownSweepClear) {
		if st.SoftWaiting || p.soft.paused {
			p.soft.prepare(now, obs.Position, obs.Position, o.Received, st.SoftWaiting, r.TownSweepClear)
		} else if st.Active {
			p.soft.armRebase(now, obs.Position, obs.Position, o.Received, r.TownSweepClear)
		}
	}
	p.visualFrame = frame
	if intent.ID == 0 || intent.Direction != actual {
		return prediction.Intent{}
	}
	return intent
}

func (g *mmoShell) advanceTownPrediction(now time.Time, physical, actual protocol.Direction) {
	g.advanceTownPredictionPhysical(now, physical, actual, physical == protocol.DirectionStop)
}

func (g *mmoShell) advanceTownPredictionPhysical(now time.Time, physical, actual protocol.Direction, physicalNeutral bool) {
	t, p := &g.town, &g.town.prediction
	if g.townPredictionAllowed() {
		if o, ok := t.conn.LatestTownPrediction(); ok {
			if sampled := time.Now(); sampled.After(now) {
				now = sampled
			}
			intent := p.advancePhysical(g.frame, now, t.frame, o, true, physical, actual, physicalNeutral)
			if intent.ID != 0 {
				t.pump.setBound(actual, p.scope.Epoch, intent.ID)
				return
			}
		} else {
			p.interrupt(now)
		}
	} else if p.scope.Epoch != 0 {
		p.interrupt(now)
	}
	// Existing actual movement continues, independent of prediction.
	t.pump.set(actual)
}

func (p *mmoTownPrediction) sample(frame int, now time.Time, allowed bool) (prediction.Visual, bool) {
	if !allowed || p.visualFrame == 0 || p.visualFrame != frame {
		p.soft.reset()
		return prediction.Visual{}, false
	}
	v, ok := p.core.Sample(p.scope, now, r.TownSweepClear)
	return p.soft.sample(now, v, ok, r.TownSweepClear)
}

func (g *mmoShell) sampleTownPrediction(now time.Time) (prediction.Visual, bool) {
	return g.town.prediction.sample(g.frame, now, g.townPredictionAllowed())
}

// townPredictedStride projects the displayed feet onto the walking axis.
// Reconciliation can leave the sprite behind authoritative feet while both
// continue forward. An absolute distance would run the walk cycle backwards
// as that offset shrinks; the signed offset preserves phase between snapshots.
// This is presentation only and never feeds input, reach or world state.
func townPredictedStride(serverStride float64, authoritative world.Vec, visual prediction.Visual) float64 {
	offset := visual.Position.Sub(authoritative)
	var along float64
	switch visual.Facing {
	case protocol.DirectionUp:
		along = -offset.Y
	case protocol.DirectionDown:
		along = offset.Y
	case protocol.DirectionLeft:
		along = -offset.X
	case protocol.DirectionRight:
		along = offset.X
	}
	return math.Mod(math.Mod(serverStride+along, 63)+63, 63)
}
