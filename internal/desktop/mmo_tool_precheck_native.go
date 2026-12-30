//go:build !js

package desktop

import (
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// This filter can only decline a new click; it is never command admission.
// Use the actual stopped server feet, not the last drawn camera or prediction.
// A V1/unknown/old frame, mismatch, or in-flight stop falls through to the
// established cadence path. In particular, do not create a tracker or stop
// movement merely because a click failed this advisory check.
func (g *mmoShell) farmToolPrecheck(kind protocol.CommandType, cell r.Cell) string {
	v, ok := g.plainFarmView()
	if !ok {
		return ""
	}
	l, live := g.cadenceLive()
	if !live || l != v.lease {
		return ""
	}
	m := &g.movement
	raw := m.predictionConsumed // immutable validated receipt, not a prediction
	now := time.Now()
	age := now.Sub(raw.Received)
	if raw.Received.IsZero() || age < 0 || age >= 250*time.Millisecond ||
		raw.Lease != v.lease || raw.Pose != m.pose || raw.Pose.Revision != v.revision ||
		raw.Pose.Moving || raw.Self.Gate != protocol.MovementReady ||
		raw.Pose.X != v.position.X || raw.Pose.Y != v.position.Y ||
		raw.Pose.Facing != v.facing || g.observedFloor[v.owner] > v.revision {
		return ""
	}
	return farmToolPrecheckNotice(v.state, v.position, kind, cell, g.commands.crop)
}

// Only stable, inexpensive negatives. The server has the exact 64/32px
// reach rule; tolerate another 8px near the boundary and let it decide.
// Never reject a time-sensitive growth/moisture condition, charged-pattern
// anchor, or collision based on the snapshot. No copies, Targets, Use, or
// durable mutation; the original command path remains unchanged on a pass.
func farmToolPrecheckNotice(s *r.State, feet world.Vec, kind protocol.CommandType, cell r.Cell, crop r.Crop) string {
	if s == nil || !cell.Valid() || math.IsNaN(feet.X) || math.IsNaN(feet.Y) ||
		math.IsInf(feet.X, 0) || math.IsInf(feet.Y, 0) {
		return ""
	}
	limit := 72.0
	switch kind {
	case protocol.CommandStrikeSurface:
		limit = 40
	case protocol.CommandSow, protocol.CommandHarvest, protocol.CommandWater, protocol.CommandHoe, protocol.CommandClear:
	default:
		return ""
	}
	if world.Dist2(feet, cell.Center()) > limit*limit {
		return "Ô này quá xa. Hãy đến gần hơn."
	}
	p, exists := s.Fields[cell.ID()]
	switch kind {
	case protocol.CommandSow:
		switch {
		case crop.Valid() && s.BagQty(r.SeedItem(crop)) <= 0:
			return "Không còn hạt giống đang chọn."
		case !exists || p.Bare:
			return "Hãy cuốc đất trước khi gieo."
		case p.Planted:
			return "Ô đất đã có cây."
		}
	case protocol.CommandHarvest:
		if !exists || !p.Planted {
			return "Ô đất chưa có cây để thu hoạch."
		}
	case protocol.CommandWater:
		if s.Can == 0 {
			return "Bình tưới hết nước. Hãy châm thêm."
		}
	}
	return ""
}
