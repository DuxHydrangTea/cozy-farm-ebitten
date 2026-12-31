//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Select an explicit, reachable well doorway or water cell. Match the
// server's refill intent reach (25px well / 76px shore), never Nearby's
// generic object fallback. Explicit authority feet avoid copying State.
func mmoRefillTarget(v mmoFarmActionView) (r.Cell, bool) {
	s := v.state
	if s == nil || s.Can >= s.Capacity() {
		return r.Cell{}, false
	}
	best, bestD := r.Cell{}, 76.*76.+1
	found := false
	take := func(cell r.Cell) {
		d := world.Dist2(cell.Center(), v.position)
		if d < bestD {
			best, bestD, found = cell, d, true
		}
	}
	for _, o := range s.Objects {
		if o.Kind == r.Well {
			door := o.Door()
			if door.Valid() && world.Dist2(door.Center(), v.position) <= 25*25 && s.Fits(door.Center()) {
				take(door)
			}
		}
	}
	row, col := int(v.position.Y)/r.Tile, int(v.position.X)/r.Tile
	for rr := row - 5; rr <= row+5; rr++ {
		for cc := col - 5; cc <= col+5; cc++ {
			cell := r.At(rr, cc)
			if s.CanRefillFrom(cell, v.position) {
				take(cell)
			}
		}
	}
	return best, found
}

func (g *mmoShell) requestMMORefill() bool {
	if g.townBlocksFarm() || g.shipping.open || g.inputFocusBlocked {
		return false
	}
	v, ok := g.plainFarmView()
	if !ok {
		g.notice = "Dừng lại và chờ đồng bộ trước khi châm bình."
		return false
	}
	if v.state.Can >= v.state.Capacity() {
		g.notice = "Bình đã đầy."
		return false
	}
	cell, ok := mmoRefillTarget(v)
	if !ok {
		g.notice = "Đến gần cửa giếng hoặc bờ nước để châm bình."
		return false
	}
	return g.sendPlainFarmAction(v, protocol.CommandRefill, protocol.TilePayload{Row: cell.Row, Col: cell.Col})
}

func (g *mmoShell) updateMMORefill() bool {
	if g.townBlocksFarm() || g.shipping.open || !g.commandAvailable() || !g.controls.interact() {
		return false
	}
	// Stop/requesting movement can race a last stationary server packet.
	// Re-evaluate the current gates without entering a second movement state.
	probe := g.player
	if g.applyFarmInput(&probe) != protocol.DirectionStop {
		g.notice = "Dừng di chuyển trước khi châm bình."
		return true
	}
	g.requestMMORefill()
	return true
}

func (g *mmoShell) drawMMORefillHint(dst *e.Image) {
	if g.townBlocksFarm() || g.preview == nil || !g.commandAvailable() {
		return
	}
	s := g.preview.s
	label := fmt.Sprintf("Bình %d/%d", s.Can, s.Capacity())
	if v, ok := g.plainFarmView(); ok {
		if _, near := mmoRefillTarget(v); near {
			label += " · E Châm bình"
		}
	}
	g.ui.fitLabel(dst, 810, 688, 420, label, 19, cream)
}

// Receipt validation checks the canonical shape already; this additionally
// ties a refill to its exact pre-command tank and (when still the receipt
// revision) the installed server projection. Never synthesize a fill.
type mmoRefillWitness struct {
	requestID        string
	before, capacity int
}

// A terminal structurally valid receipt with missing/contradictory local
// tank evidence is not a second purchase/action. Retain the immutable
// intent/receipt/floor until an explicit authenticated fresh read resolves
// it. A newer verified revision can recover the account without asserting
// the original mutation succeeded.
type mmoRefillAnomaly struct {
	request    protocol.CommandRequest
	receipt    protocol.CommandResponse
	witness    mmoRefillWitness
	deltaValid bool
}

func (g *mmoShell) refillAnomalyLocked() bool {
	_, ok := g.refillAnomalies[g.commandOwner()]
	return ok
}

func (g *mmoShell) verifyMMORefillResult(owner mmoCommandOwner, q *protocol.CommandRequest, out *client.CommandOutcome, state *r.State) error {
	if q.Type != protocol.CommandRefill {
		return nil
	}
	w, ok := g.refillWitnesses[owner]
	if !out.RetrySame {
		delete(g.refillWitnesses, owner)
	}
	if out.Receipt == nil {
		return nil
	}
	var receipt struct {
		Quantity int `json:"quantity"`
	}
	deltaValid := ok && w.requestID == q.RequestID && w.before >= 0 && w.capacity > w.before &&
		json.Unmarshal(out.Receipt.Result, &receipt) == nil && receipt.Quantity == w.capacity-w.before
	readValid := out.ReadErr == nil && state != nil && out.Loaded.Farm.Revision >= out.Receipt.Revision
	if deltaValid && readValid && (out.Loaded.Farm.Revision > out.Receipt.Revision || state.Can == w.capacity && state.Capacity() == w.capacity) {
		return nil
	}
	a := mmoRefillAnomaly{request: *q, receipt: *out.Receipt, witness: w, deltaValid: deltaValid}
	a.request.Payload = bytes.Clone(q.Payload)
	a.receipt.Result = bytes.Clone(out.Receipt.Result)
	if g.refillAnomalies == nil {
		g.refillAnomalies = make(map[mmoCommandOwner]mmoRefillAnomaly)
	}
	g.refillAnomalies[owner] = a
	return errors.New("refill evidence unavailable or inconsistent")
}

func (g *mmoShell) reconcileMMORefill(loaded client.Loaded, state *r.State) bool {
	owner := g.commandOwner()
	a, ok := g.refillAnomalies[owner]
	if !ok {
		return true
	}
	if state == nil || loaded.Profile.Account.ID != owner.account || loaded.Profile.FarmID != owner.farm ||
		loaded.Farm.FarmID != owner.farm || loaded.Farm.Revision < g.acknowledgedFloor[owner] || loaded.Farm.Revision < a.receipt.Revision {
		return false
	}
	if loaded.Farm.Revision == a.receipt.Revision && (!a.deltaValid || state.Can != a.witness.capacity || state.Capacity() != a.witness.capacity) {
		return false
	}
	delete(g.refillAnomalies, owner)
	g.notice = "Đã đọc lại trạng thái nông trại từ server."
	return true
}
