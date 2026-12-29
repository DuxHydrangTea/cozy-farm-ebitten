//go:build !js

package desktop

import (
	"math"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// mmoFarmActionView is an ephemeral read model for fresh plain farm intents.
// Snapshot values remain owned by the renderer: never run an offline
// mutator against state or its shallow projection. Refresh the guard at
// confirmation; never retain an offline quote/ticket in an online menu.
type mmoFarmActionView struct {
	owner    mmoCommandOwner
	state    *r.State
	revision int64
	lease    client.CadenceLease
	position world.Vec
	facing   protocol.Direction
}

func (g *mmoShell) plainFarmView() (mmoFarmActionView, bool) {
	owner := g.commandOwner()
	_, command := g.api.(client.CommandAPI)
	if g.helpBlocksInput() || !command || g.farmMap.phase != "" || g.indoor.mode != "" || g.farmNeutral || g.refillAnomalyLocked() || g.townBlocksFarm() || g.inputFocusBlocked || g.auth.AccessToken == "" ||

		owner.account == "" || owner.farm == "" || g.preview == nil ||
		g.preview.s == nil || g.preview.s.InTown() || g.preview.s.InInterior() ||
		g.loaded.Farm.FarmID != owner.farm || g.loaded.Profile.Account.ID != owner.account || g.loaded.Profile.FarmID != owner.farm || !g.hasRevision ||
		g.loaded.Farm.Revision != g.lastRevision ||
		g.loaded.Farm.Revision < g.acknowledgedFloor[owner] ||
		g.pending != nil || g.commands.busy || g.commands.retry != nil ||
		g.cadencePending() || g.cadenceVisualActive() ||
		!g.movement.enabled || g.movement.socket == nil || !g.movement.hasPose {
		return mmoFarmActionView{}, false
	}
	if _, unresolved := g.unresolved[owner]; unresolved {
		return mmoFarmActionView{}, false
	}
	// Read the live socket, not the interpolated camera or persisted player.
	// Server ticks/ack sequence can advance without invalidating a stationary
	// preview, but mode, generation, revision and real feet cannot.
	pose, lease, ok := g.movement.socket.StoppedWitness()
	if !ok || lease.AccountID != owner.account || lease.FarmID != owner.farm || pose.Moving || pose.Generation != lease.Generation || pose.Generation != g.movement.pose.Generation ||
		pose.Revision != g.loaded.Farm.Revision ||
		math.IsNaN(pose.X) || math.IsNaN(pose.Y) || math.IsInf(pose.X, 0) || math.IsInf(pose.Y, 0) {
		return mmoFarmActionView{}, false
	}
	return mmoFarmActionView{owner, g.preview.s, pose.Revision, lease, world.Vec{X: pose.X, Y: pose.Y}, pose.Facing}, true
}

// sendPlainFarmAction is for a fresh typed non-timed request. Recovery of an
// uncertain UUID continues through reconnect/sendFarmCommand, unchanged.
func (g *mmoShell) sendPlainFarmAction(view mmoFarmActionView, kind protocol.CommandType, payload any) bool {
	current, ok := g.plainFarmView()
	if !ok || current != view {
		g.notice = "Vị trí hoặc nông trại đã đổi. Hãy chọn lại."
		return false
	}
	q, err := client.NewNonToolCommand(view.revision, kind, payload)
	if err != nil {
		g.notice = "Không tạo được yêu cầu hợp lệ."
		return false
	}
	g.sendFarmCommand(q)
	if g.pending != nil && kind == protocol.CommandRefill {
		if g.refillWitnesses == nil {
			g.refillWitnesses = make(map[mmoCommandOwner]mmoRefillWitness)
		}
		g.refillWitnesses[view.owner] = mmoRefillWitness{requestID: q.RequestID, before: view.state.Can, capacity: view.state.Capacity()}
	}
	return g.pending != nil
}

// A menu review may remain displayed across an ordinary in-flight Stop
// keepalive. This is NEVER authority to send: only plainFarmView obtains the
// atomic stopped witness. Reject changed owner/mode/revision/connection,
// stale/disconnected pose, actual movement or changed feet/facing.
func (g *mmoShell) sameFarmReviewContext(v mmoFarmActionView) bool {
	if g.townBlocksFarm() || g.refillAnomalyLocked() || g.inputFocusBlocked || g.preview == nil ||
		g.preview.s != v.state || g.preview.s == nil || g.preview.s.InTown() || g.preview.s.InInterior() ||
		g.commandOwner() != v.owner || g.auth.AccessToken == "" || g.loaded.Farm.Revision != v.revision ||
		g.lastRevision != v.revision || g.acknowledgedFloor[v.owner] > v.revision ||
		g.pending != nil || g.commands.retry != nil || g.cadencePending() || !g.movement.enabled || g.movement.socket == nil {
		return false
	}
	lease, live := g.movement.socket.CadenceLease()
	p, ok := g.movement.socket.LatestPose()
	return live && ok && lease == v.lease && p.Generation == lease.Generation && p.Revision == v.revision && !p.Moving &&
		p.X == v.position.X && p.Y == v.position.Y && p.Facing == v.facing
}
