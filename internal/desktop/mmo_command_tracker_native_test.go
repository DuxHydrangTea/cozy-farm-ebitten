//go:build !js

package desktop

import (
	"context"
	"testing"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOCommandTrackerTransitions(t *testing.T) {
	var tracker mmoCommandTracker
	owner := mmoCommandOwner{"acct", "farm"}
	other := mmoCommandOwner{"acct", "other"}
	q, err := client.NewCommand(1, protocol.CommandHarvest, 3, 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	original := cloneMMORequest(q)
	if !tracker.begin(owner, q, client.ModeFarm, nil) || tracker.pending(owner).phase != commandSubmitted {
		t.Fatal("submission")
	}
	q.Payload[0] ^= 1
	if !sameMMORequest(original, tracker.pending(owner).request) || tracker.unresolved(other) {
		t.Fatal("request alias or scope leak")
	}
	tracker.settle(owner, q, &client.CommandOutcome{})
	if tracker.pending(owner).phase != commandSubmitted || tracker.begin(owner, original, client.ModeFarm, nil) {
		t.Fatal("stale completion or duplicate POST")
	}
	tracker.interrupt(owner)
	if tracker.pending(owner).phase != commandUncertain || tracker.begin(owner, q, client.ModeFarm, nil) || tracker.begin(owner, original, client.ModeTown, nil) {
		t.Fatal("request or origin changed")
	}
	if !tracker.begin(owner, original, client.ModeFarm, nil) || tracker.pending(owner).phase != commandReconciling {
		t.Fatal("reconcile")
	}
	tracker.settle(owner, original, &client.CommandOutcome{RetrySame: true})
	tracker.installed(owner, 2)
	if tracker.pending(owner).phase != commandUncertain {
		t.Fatal("GET cannot settle an unknown POST")
	}
	tracker.begin(owner, original, client.ModeFarm, nil)
	tracker.settle(owner, original, &client.CommandOutcome{Receipt: &protocol.CommandResponse{Revision: 2}, ReadErr: client.ErrTransport})
	tracker.installed(other, 2)
	tracker.installed(owner, 1)
	entry := tracker.byOwner[owner]
	if entry == nil || entry.phase != commandSynchronizing || entry.request.RequestID != "" || entry.intent != nil || tracker.unresolved(owner) || tracker.begin(owner, original, client.ModeFarm, nil) {
		t.Fatal("known receipt can replay or floor lost")
	}
	tracker.installed(owner, 2)
	if len(tracker.byOwner) != 0 {
		t.Fatal("not complete")
	}
	tracker.begin(owner, original, client.ModeFarm, nil)
	tracker.settle(owner, original, &client.CommandOutcome{CommandErr: client.ErrResponse})
	if len(tracker.byOwner) != 0 {
		t.Fatal("definitive rejection retained")
	}
}

func TestMMOCommandTrackerRelogin(t *testing.T) {
	g, api, _ := makeMMOCommandQA(t)
	owner := g.commandOwner()
	api.failFirst = true
	g.newFarmCommand(r.At(3, 4))
	replayWorker(t, g)
	original := cloneMMORequest(api.requests[0])
	g.commands.retry.Payload[0] ^= 1
	g.retryMMOCommand()
	if g.pending != nil {
		t.Fatal("accepted mutated retry")
	}
	epoch := g.sessionEpoch
	g.username, g.password = "remember", "secret"
	g.helpUI.open = true
	g.resetSession()
	if g.sessionEpoch != epoch+1 || g.auth.AccessToken != "" || g.username != "remember" || g.password != "" || g.preview != nil || g.cachedPreview != nil || g.helpUI.open || g.commands.retry != nil || !g.tracker.unresolved(owner) {
		t.Fatal("wrong session lifetime")
	}
	g.auth = api.a
	g.restoreUnresolvedCommand()
	if g.commands.retry == nil || !sameMMORequest(original, *g.commands.retry) {
		t.Fatal("lost original after login")
	}
}

func TestMMOCommandLateReceiptAfterCancel(t *testing.T) {
	g, _, _ := makeMMOCommandQA(t)
	a := g.auth
	g.newFarmCommand(r.At(3, 4))
	owner := g.commandOwner()
	entry := g.tracker.pending(owner)
	if entry == nil {
		t.Fatal("missing command")
	}
	q := cloneMMORequest(entry.request)
	g.cancel()
	// Even if presented to the dispatcher, a canceled response cannot
	// rotate auth, raise the floor, or classify a new session as broken.
	late := mmoCommandResult{owner: owner, request: &q, command: &client.CommandOutcome{Receipt: &protocol.CommandResponse{Revision: 2}, ReadErr: client.ErrIdentity}}
	g.recoveryObserve(late.applyMMO(g, mmoViewWitness{}))
	if g.auth != a || entry.phase != commandUncertain || g.acknowledgedFloor[owner] != 0 || g.lastRevision != 1 {
		t.Fatal("canceled result installed")
	}
}

// A terminal rejection and a lost receipt can both end with a failed
// snapshot read. Only the latter permits another POST with the same UUID.
type rejectedCommandQA struct{ *commandQAMock }

func (m rejectedCommandQA) Command(_ context.Context, _ string, q protocol.CommandRequest) (protocol.CommandResponse, error) {
	m.requests = append(m.requests, q)
	return protocol.CommandResponse{}, &client.Error{Status: 409, Code: string(protocol.CodeBagFull)}
}

func TestMMOCommandRejectedThenFailedRead(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	owner := g.commandOwner()
	g.api = rejectedCommandQA{m}
	m.failRead = true
	g.newFarmCommand(r.At(3, 4))
	replayWorker(t, g)
	if g.preview != nil || g.commands.busy || g.commands.retry != nil || g.recoveryKind() != "farm" || g.acknowledgedFloor[owner] != 0 || len(m.requests) != 1 {
		t.Fatal("failed refresh after rejection should require a read only")
	}
	m.failRead = false
	m.farm.Revision = 1 // no mutation took place
	g.reconnect()
	replayWorker(t, g)
	if len(m.requests) != 1 || g.preview == nil || g.lastRevision != 1 || g.recoveryKind() != "" {
		t.Fatal("recovery replayed a rejected action or required an unearned revision")
	}
	g.api = m
	m.farm.Revision = 2
	g.newFarmCommand(r.At(3, 4))
	replayWorker(t, g)
	if len(m.requests) != 2 || m.requests[1].RequestID == m.requests[0].RequestID || g.lastRevision != 2 || g.acknowledgedFloor[owner] != 2 || g.commands.retry != nil {
		t.Fatal("a fresh action after recovery must use a new request and settle once")
	}
}
