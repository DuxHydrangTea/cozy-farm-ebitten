//go:build !js

package desktop

import (
	"context"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// The existing location() derives the playable state from the live leases.
// Enter only after snapshot validation. Keep uncertain transitions in recovery.
func (g *mmoShell) enterIndoor(v *mmoIndoorResult) {
	g.closeFarmMovement()
	if g.indoor.socket != nil {
		g.indoor.socket.Close()
	}
	g.indoor.socket = v.recovery.Indoor
	g.indoor.mode = "room"
	g.indoor.neutral = true
}
func (g *mmoShell) enterTown(res *mmoTownResult) {
	t := &g.town
	t.joined = res.joined
	t.conn = res.conn
	t.frame = res.frame
	t.hasFrame = true
	t.mode = "town"
	t.requireNeutral = true
	// Complete the UI join only after the actual self frame. A recovery may
	// have no pending selector (disconnect), so rebind a fresh selector epoch.
	if !t.panel.joined(t.epoch, t.target, res.joined.PublicActorID, "") {
		_ = t.panel.channels.ConfirmConnected(res.joined.ChannelID)
		_ = t.panel.peers.Join(res.joined.ChannelID, res.joined.PublicActorID)
	}
	t.panel.streamEpoch = res.conn.Generation()
	t.uncertain = false
	t.panel.open = false
	_, _ = t.panel.acceptSnapshot(res.frame.Generation, res.frame.Snapshot, res.frame.Received)
	life, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	t.frames, t.terminal = t.conn.Frames(life)
	t.pump = newMMOTownDirectionPump(life, t.conn)
	g.bindTownPrediction()
}

// A Town return retires its streams before installing the farm snapshot.
func (g *mmoShell) exitTownForFarm() {
	g.closeFarmMovement()
	g.resetMMOTown()
}

// Indoor validates and installs the farm snapshot before handing off movement.
func (g *mmoShell) resumeFarmFromIndoor(v *mmoIndoorResult) {
	g.resetMMOIndoor()
	g.closeFarmMovement()
	g.finishFarmMovement(mmoMovementResult{movement: v.recovery.Farm})
	g.farmNeutral = true
}
func (g *mmoShell) suspendLocation() {
	g.farmNeutral = true
	g.town.requireNeutral = true
	g.indoor.neutral = true
	if g.movement.socket != nil {
		g.movement.socket.SetDirection(protocol.DirectionStop)
	}
	if g.indoor.socket != nil {
		g.indoor.socket.SetDirection(protocol.DirectionStop)
	}
	if g.town.pump != nil {
		g.town.pump.set(protocol.DirectionStop)
	}
	// Retire the exact mode lease before any subsequent read/replay.
	// Preserve the intended recovery kind (especially an uncertain leave).
	switch {
	case g.indoor.mode != "":
		g.recoverIndoorView()
	case g.town.mode == "town":
		g.recoverTownCommandView()
	case g.town.mode == "recover_join" || g.town.mode == "recover_leave":
		g.closeTownStream()
	default:
		g.closeFarmMovement()
	}
}
func (g *mmoShell) exitSessionLocations() {
	g.resetMMOTown()
	g.resetMMOIndoor()
	g.farmNeutral = false
	g.closeFarmMovement()
}
