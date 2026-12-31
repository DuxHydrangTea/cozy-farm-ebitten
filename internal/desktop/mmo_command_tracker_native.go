//go:build !js

package desktop

import (
	"bytes"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// A missing entry is idle/completed. Only submitted and reconciling have
// a worker. An uncertain POST keeps its exact identity, even across login.
// Acknowledgement or rejection ends POST authority immediately. A pending
// verified read retains only a revision, never a replayable request.
type mmoCommandPhase uint8

const (
	commandSubmitted mmoCommandPhase = iota + 1
	commandUncertain
	commandReconciling
	commandSynchronizing
)

type mmoTrackedCommand struct {
	phase   mmoCommandPhase
	request protocol.CommandRequest
	scope   client.ModeCommandScope
	intent  *client.ModeCommandIntent
	floor   int64
}

type mmoCommandTracker struct {
	byOwner map[mmoCommandOwner]*mmoTrackedCommand
}

func (t *mmoCommandTracker) pending(owner mmoCommandOwner) *mmoTrackedCommand {
	entry := t.byOwner[owner]
	if entry == nil || entry.phase == commandSynchronizing {
		return nil
	}
	return entry
}

func (t *mmoCommandTracker) unresolved(owner mmoCommandOwner) bool {
	return t.pending(owner) != nil
}

func cloneMMORequest(q protocol.CommandRequest) protocol.CommandRequest {
	q.Payload = bytes.Clone(q.Payload)
	return q
}

// Commit the transition only after all capability and lease checks pass.
// Upgrading a legacy request to a receipt-only intent is allowed once.
func (t *mmoCommandTracker) begin(owner mmoCommandOwner, q protocol.CommandRequest, scope client.ModeCommandScope, intent *client.ModeCommandIntent) bool {
	if intent != nil && !sameMMORequest(intent.Request(), q) {
		return false
	}
	entry := t.byOwner[owner]
	if entry == nil {
		if t.byOwner == nil {
			t.byOwner = make(map[mmoCommandOwner]*mmoTrackedCommand)
		}
		entry = &mmoTrackedCommand{phase: commandSubmitted, request: cloneMMORequest(q), scope: scope}
		t.byOwner[owner] = entry
	} else {
		if entry.phase != commandUncertain || entry.scope != scope || !sameMMORequest(entry.request, q) {
			return false
		}
		if entry.intent != nil && intent == nil {
			return false
		}
		entry.phase = commandReconciling
	}
	if intent != nil && entry.intent == nil {
		immutable := *intent
		entry.intent = &immutable
	}
	return true
}

func (t *mmoCommandTracker) interrupt(owner mmoCommandOwner) {
	if entry := t.pending(owner); entry != nil {
		entry.phase = commandUncertain
	}
}

func (entry *mmoTrackedCommand) accepts(q protocol.CommandRequest) bool {
	return entry != nil && (entry.phase == commandSubmitted || entry.phase == commandReconciling) && sameMMORequest(entry.request, q)
}

func (t *mmoCommandTracker) settle(owner mmoCommandOwner, q protocol.CommandRequest, out *client.CommandOutcome) {
	entry := t.pending(owner)
	if !entry.accepts(q) {
		return
	}
	switch {
	case out.RetrySame:
		entry.phase = commandUncertain
	case out.Receipt != nil:
		*entry = mmoTrackedCommand{phase: commandSynchronizing, floor: out.Receipt.Revision}
	case out.ReadErr != nil:
		// No new lower bound on rejection. Existing owner floors still apply.
		*entry = mmoTrackedCommand{phase: commandSynchronizing}
	default:
		// Definitive rejection without a required recovery read.
		delete(t.byOwner, owner)
	}
}

func (t *mmoCommandTracker) installed(owner mmoCommandOwner, revision int64) {
	if entry := t.byOwner[owner]; entry != nil && entry.phase == commandSynchronizing && revision >= entry.floor {
		delete(t.byOwner, owner)
	}
}

// Other transports (cadence, fishing and indoor) retain their own receipt
// semantics but all authoritative acknowledgements share this lower bound.
func (r *mmoOwnerRecords) acknowledge(owner mmoCommandOwner, revision int64) {
	if r.acknowledgedFloor == nil {
		r.acknowledgedFloor = make(map[mmoCommandOwner]int64)
	}
	r.acknowledgedFloor[owner] = max(r.acknowledgedFloor[owner], revision)
}

func (r *mmoOwnerRecords) observeRevision(owner mmoCommandOwner, revision int64) {
	if r.observedFloor == nil {
		r.observedFloor = make(map[mmoCommandOwner]int64)
	}
	r.observedFloor[owner] = revision
}
