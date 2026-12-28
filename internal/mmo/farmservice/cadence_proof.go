package farmservice

import (
	"bytes"
	"encoding/json"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/storage"
	r "cozyfarm.local/golang/internal/world/river"
)

// A value-only internal witness tied to a fully validated committed read and
// the exact active immutable registry; never serialized or derived from a
// candidate's data. PendingAction binds it to its immutable lease/intent.
type cadenceProof struct {
	fingerprint storage.FarmFingerprint
	registry    *rc.Registry
}

func makeCadenceProof(snap storage.Snapshot, registry *rc.Registry) cadenceProof {
	if registry == nil || rc.Active() != registry || !snap.Representation.Valid() {
		return cadenceProof{}
	}
	return cadenceProof{fingerprint: storage.FarmFingerprint{
		OwnerID: snap.OwnerID, FarmID: snap.FarmID, SchemaVersion: snap.SchemaVersion,
		Revision: snap.Revision, LastSimulatedAt: snap.LastSimulatedAt, Representation: snap.Representation,
	}, registry: registry}
}

func (p cadenceProof) valid() bool {
	return p.registry != nil && p.fingerprint.Representation.Valid()
}

func (p cadenceProof) currentContent() bool { return p.valid() && p.registry == rc.Active() }

func (p cadenceProof) matches(snap storage.Snapshot) bool {
	f := p.fingerprint
	return p.currentContent() && snap.Representation.Valid() && f.Representation == snap.Representation &&
		f.OwnerID == snap.OwnerID && f.FarmID == snap.FarmID && f.Revision == snap.Revision &&
		f.SchemaVersion == snap.SchemaVersion && f.LastSimulatedAt.Equal(snap.LastSimulatedAt)
}

// verifyArmView runs only for the optional probe repository, inside the
// existing full owned ARM callback. Strong actor evidence can prove equality
// directly. After a successful publish we have weak canonical evidence only;
// compare detached typed durable state (not raw JSON key order), including
// the committed Player, all fields/objects, economy and cursor. Transient
// derived caches are excluded by the same serializer used by domain.encode.
func verifyArmView(a *movementActor, before storage.Snapshot) (*r.State, cadenceProof, error) {
	if before.Representation == (storage.RepresentationFingerprint{}) && !a.viewProof.valid() && !a.viewProjected {
		// Legacy/no proof keeps the established full Apply/LockTool path.
		return a.view, cadenceProof{}, nil
	}
	if !before.Representation.Valid() || a.viewRegistry == nil || a.viewRegistry != rc.Active() {
		return nil, cadenceProof{}, storage.ErrRepresentationDrift
	}
	proof := makeCadenceProof(before, a.viewRegistry)
	if !proof.valid() {
		return nil, cadenceProof{}, storage.ErrRepresentationDrift
	}
	if a.viewProof.valid() {
		if !a.viewProof.matches(before) {
			return nil, cadenceProof{}, storage.ErrRepresentationDrift
		}
		if !a.view.FarmSweepClear(a.view.Player, a.view.Player) || !a.view.FarmSweepClear(a.pos, a.pos) {
			return nil, cadenceProof{}, storage.ErrRepresentationDrift
		}
		return a.view, proof, nil
	}
	fresh, err := domain.Decode(fromSnapshot(before))
	if err != nil {
		return nil, cadenceProof{}, err
	}
	oldBytes, err := json.Marshal(a.view)
	if err != nil {
		return nil, cadenceProof{}, storage.ErrUnavailable
	}
	newBytes, err := json.Marshal(fresh)
	if err != nil {
		return nil, cadenceProof{}, storage.ErrUnavailable
	}
	if !bytes.Equal(oldBytes, newBytes) || !fresh.FarmSweepClear(fresh.Player, fresh.Player) || !fresh.FarmSweepClear(a.pos, a.pos) || !proof.currentContent() {
		return nil, cadenceProof{}, storage.ErrRepresentationDrift
	}
	return fresh, proof, nil
}

func liveCadenceProof(a *movementActor, l MovementLease, owner, farm, session string, i domain.ToolIntent, tick uint64) cadenceProof {
	if a == nil || a.pending == nil || a.suspended || a.expired || tick-a.lastTouch >= MovementLeaseTimeout ||
		!samePrincipal(l, owner, farm, session) || a.lease != l || a.pending.lease != l ||
		a.rev != i.Revision() || !sameIntent(a.pending.intent, i) {
		return cadenceProof{}
	}
	return a.pending.proof
}

func dropCadenceActor(e *movementEntry, l MovementLease) {
	if e.actor != nil && e.actor.lease == l {
		e.actor.retirePending()
		e.actor.stop()
		e.actor = nil
	}
}
