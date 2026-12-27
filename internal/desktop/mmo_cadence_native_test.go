//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

type cadenceDesktopMock struct {
	*commandQAMock
	lease   client.CadenceLease
	online  bool
	failArm bool
	absent  bool
	tickets []client.CadenceTicket
}

func (m *cadenceDesktopMock) CadenceLease() (client.CadenceLease, bool) { return m.lease, m.online }
func (m *cadenceDesktopMock) SendCadence(_ context.Context, t client.CadenceTicket) ([]byte, error) {
	m.tickets = append(m.tickets, t)
	if t.Operation == client.CadenceArm && m.failArm {
		return nil, client.ErrTransport
	}
	now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	ack := client.CadenceAck{Type: "farm_action_ack", RequestID: t.Intent.RequestID, Generation: t.Lease.Generation, Revision: t.Intent.ExpectedRevision, ServerTime: now}
	switch t.Operation {
	case client.CadenceArm:
		ack.Phase = "armed"
		v := now.Add(4 * time.Second)
		ack.ExpiresAt = &v
	case client.CadenceRelease:
		ack.Phase = "scheduled"
		v := now.Add(200 * time.Millisecond)
		ack.ImpactAt = &v
		exp := v.Add(5 * time.Second)
		ack.ExpiresAt = &exp
	case client.CadenceStatus:
		if m.absent {
			ack.Phase = "not_pending"
			ack.Generation = 0
			return json.Marshal(ack)
		}
		raw := json.RawMessage(`{"affected":1}`)
		switch t.Intent.Type {
		case protocol.CommandHarvest:
			raw = json.RawMessage(`{"affected":1,"item_id":32,"quantity":100}`)
		case protocol.CommandWater:
			raw = json.RawMessage(`{"affected":3}`)
		case protocol.CommandHoe:
			raw = json.RawMessage(`{"affected":2}`)
		}
		return json.Marshal(protocol.CommandResponse{Revision: t.Intent.ExpectedRevision + 1, ServerTime: now, Result: raw})
	case client.CadenceCancel:
		ack.Phase = "cancelled"
	}
	return json.Marshal(ack)
}
func makeCadenceDesktopQA(t *testing.T) (*mmoShell, *cadenceDesktopMock, []byte) {
	t.Helper()
	g, m, original := makeMMOCommandQA(t)
	a := &cadenceDesktopMock{commandQAMock: m, lease: client.CadenceLease{AccountID: m.a.Account.ID, FarmID: m.a.FarmID, Connection: 1, Generation: 7}, online: true}
	g.api = a
	return g, a, original
}
func TestMMOCadenceDesktopNoDirectFallbackOrPendingSuccess(t *testing.T) {
	g, m, original := makeCadenceDesktopQA(t)
	g.newFarmCommand(r.At(3, 4))
	if g.pending == nil || !g.cadencePending() {
		t.Fatal("arm missing")
	}
	g.advanceCadence(true, false) // release edge before poll ARM ACK.
	pollCommandQA(t, g)
	if len(m.requests) != 0 || len(m.tickets) != 2 || m.tickets[0].Operation != client.CadenceArm || m.tickets[1].Operation != client.CadenceRelease || m.tickets[0].Intent.RequestID != m.tickets[1].Intent.RequestID || g.cadenceTracker().Phase() != client.CadenceScheduled {
		t.Fatal("direct fallback or wrong release path")
	}
	raw, _ := json.Marshal(g.preview.s)
	if !bytes.Equal(raw, original) || g.loaded.Farm.Revision != 1 {
		t.Fatal("pending ACK mutated economy/snapshot")
	}
	// A second click and explicit direct tool call cannot bypass pending.
	g.newFarmCommand(r.At(9, 9))
	g.sendFarmCommand(m.tickets[0].Intent)
	if g.pending != nil || len(m.requests) != 0 {
		t.Fatal("direct bypass")
	}
	g.cadence.nextPoll = time.Time{}
	g.advanceCadence(false, false)
	pollCommandQA(t, g) // status receipt and GET.
	if g.cadencePending() || g.loaded.Farm.Revision != 2 || len(m.requests) != 0 || len(m.tickets) != 3 {
		t.Fatal("terminal receipt/read did not resolve")
	}
	if g.notice != "Server đã thu +100 nông sản vào túi." {
		t.Fatal("receipt presentation", g.notice)
	}
}
func TestMMOCadenceDesktopReconnectStatusOnly(t *testing.T) {
	g, m, _ := makeCadenceDesktopQA(t)
	m.failArm = true
	m.absent = true
	g.newFarmCommand(r.At(3, 4))
	g.advanceCadence(true, false)
	pollCommandQA(t, g)
	if g.cadenceTracker().Phase() != client.CadenceUnresolved || len(m.tickets) != 1 {
		t.Fatal("arm uncertainty")
	}
	m.lease.Connection++
	m.lease.Generation++
	g.advanceCadence(false, false) // invalidate old connection; no auto release.
	g.cadence.nextPoll = time.Time{}
	g.advanceCadence(false, false)
	pollCommandQA(t, g)
	if g.cadencePending() || len(m.tickets) != 2 || m.tickets[1].Operation != client.CadenceStatus || m.tickets[0].Intent.RequestID != m.tickets[1].Intent.RequestID || len(m.requests) != 0 {
		t.Fatal("reconnect did not reconcile exact status")
	}
}
func TestMMOCadenceDesktopMissingLeaseNeverDirectPOST(t *testing.T) {
	g, m, _ := makeCadenceDesktopQA(t)
	m.online = false
	g.newFarmCommand(r.At(3, 4))
	if g.pending != nil || g.cadencePending() || len(m.requests) != 0 || len(m.tickets) != 0 || g.notice == "" {
		t.Fatal("missing lease fell back")
	}
}

func TestMMOCadenceVisualIsBoundedPresentationOnly(t *testing.T) {
	start := time.Now()
	v := mmoCadenceVisual{id: "qa", start: start}
	if p, ok := v.pose(start.Add(200 * time.Millisecond)); !ok || p.tick != 12 {
		t.Fatal("wrong cosmetic frame")
	}
	if _, ok := v.pose(start.Add(400 * time.Millisecond)); ok {
		t.Fatal("visual overran native swing")
	}
}

func TestMMOCadenceNativeAllToolInputRoutes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		index int
		kind  protocol.CommandType
	}{
		{"sow", 0, protocol.CommandSow}, {"water", 1, protocol.CommandWater}, {"harvest", 2, protocol.CommandHarvest},
		{"hoe", 3, protocol.CommandHoe}, {"clear", 4, protocol.CommandClear}, {"strike", 4, protocol.CommandStrikeSurface},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m, _ := makeCadenceDesktopQA(t)
			g.commands.crop = r.CropWheat
			g.commands.cropChosen = true
			q := r.At(59, 94)
			if tc.kind == protocol.CommandStrikeSurface {
				found := false
				g.preview.s.SurfaceResources(func(n r.SurfaceResource) bool {
					for dr := -2; dr <= 2; dr++ {
						for dc := -2; dc <= 2; dc++ {
							c := n.Anchor.Add(dr, dc)
							if c.Valid() && g.preview.s.FarmSweepClear(c.Center(), c.Center()) {
								g.preview.s.Player = c.Center()
								q = n.Anchor
								found = true
								return false
							}
						}
					}
					return true
				})
				if !found {
					t.Fatal("no authored resource in native fixture")
				}
			}
			boxes := g.commandBoxes()
			b := boxes[tc.index]
			if !g.updateFarmCommands(b.x+5, b.y+5, true, false) {
				t.Fatal("toolbar hit not consumed")
			}
			cam := g.mmoCamera()
			x, y := q.Col*r.Tile*2-cam.x+16, q.Row*r.Tile*2-cam.y+16
			cell, ok := g.targetMMOCell(x, y)
			if !ok || cell != q {
				t.Fatal("target mapping")
			}
			before, _ := json.Marshal(g.preview.s)
			if !g.updateFarmCommands(x, y, true, false) || g.pending == nil {
				t.Fatal("tile did not arm")
			}
			g.advanceCadence(true, false)
			pollCommandQA(t, g)
			if len(m.tickets) != 2 || m.tickets[0].Intent.Type != tc.kind || m.tickets[1].Intent.RequestID != m.tickets[0].Intent.RequestID || len(m.requests) != 0 {
				t.Fatal("wrong tool route or direct POST")
			}
			after, _ := json.Marshal(g.preview.s)
			if !bytes.Equal(before, after) || g.cadenceTracker().Phase() != client.CadenceScheduled {
				t.Fatal("pending altered snapshot")
			}
			g.cadence.nextPoll = time.Time{}
			g.advanceCadence(false, false)
			pollCommandQA(t, g)
			if g.cadencePending() || len(m.tickets) != 3 || g.loaded.Farm.Revision != 2 {
				t.Fatal("terminal input did not reconcile")
			}
		})
	}
}
func TestMMOCadenceNativeCancelEdgeWhileArmPending(t *testing.T) {
	g, m, original := makeCadenceDesktopQA(t)
	g.newFarmCommand(r.At(59, 94))
	if !g.advanceCadence(false, true) {
		t.Fatal("cancel edge not consumed")
	}
	pollCommandQA(t, g)
	if len(m.tickets) != 2 || m.tickets[1].Operation != client.CadenceCancel || m.tickets[0].Intent.RequestID != m.tickets[1].Intent.RequestID || g.cadencePending() {
		t.Fatal("cancel input lost")
	}
	after, _ := json.Marshal(g.preview.s)
	if !bytes.Equal(original, after) || len(m.requests) != 0 {
		t.Fatal("cancel changed local farm")
	}
}

// Shared focus-edge gate runs before poll, so even an ARM callback ready
// during focus loss cannot send a previously queued RELEASE.
func TestMMOCadenceFocusLossDiscardsReleaseAndRequiresFreshPress(t *testing.T) {
	g, m, original := makeCadenceDesktopQA(t)
	g.newFarmCommand(r.At(59, 94))
	g.advanceCadence(true, false)
	g.shipping.armed = true
	if g.mmoFocusInput(false, true, false) || g.shipping.armed {
		t.Fatal("background focus gate")
	}
	pollCommandQA(t, g)
	if len(m.tickets) != 2 || m.tickets[1].Operation != client.CadenceCancel ||
		m.tickets[0].Intent.RequestID != m.tickets[1].Intent.RequestID || g.cadencePending() {
		t.Fatal("focus loss sent release or failed cancel")
	}
	g.newFarmCommand(r.At(59, 94))
	if g.pending != nil || g.mmoFocusInput(true, true, false) || g.mmoFocusInput(true, false, false) {
		t.Fatal("held/released input reused on regaining focus")
	}
	after, _ := json.Marshal(g.preview.s)
	if !bytes.Equal(original, after) || len(m.requests) != 0 {
		t.Fatal("lost focus mutated farm")
	}
	if !g.mmoFocusInput(true, false, false) {
		t.Fatal("fresh input not enabled")
	}
	g.newFarmCommand(r.At(59, 94))
	pollCommandQA(t, g)
	if len(m.tickets) != 3 || m.tickets[2].Operation != client.CadenceArm || m.tickets[2].Intent.RequestID == m.tickets[0].Intent.RequestID {
		t.Fatal("fresh press did not generate new request")
	}
}

func TestMMOFocusLossBlocksF2(t *testing.T) {
	g, m, _ := makeCadenceDesktopQA(t)
	g.openMMOShipping()
	g.shipping.armed = true
	g.mmoFocusInput(false, false, false)
	g.updateMMOShipping(mmoShipConfirm.x+1, mmoShipConfirm.y+1, true, false)
	g.confirmMMOShipment()
	if g.pending != nil || len(m.requests) != 0 || g.shipping.armed {
		t.Fatal("background shipping action permitted")
	}
	if g.mmoFocusInput(true, false, false) {
		t.Fatal("regain frame accepted")
	}
	if !g.mmoFocusInput(true, false, false) {
		t.Fatal("fresh frame blocked")
	}
}

func TestMMOFocusLossRequiresReleasedMovement(t *testing.T) {
	g, _, _ := makeCadenceDesktopQA(t)
	if g.mmoFocusInput(false, false, true) || !g.inputFocusBlocked {
		t.Fatal("missing focus gate")
	}
	for i := 0; i < 3; i++ {
		if g.mmoFocusInput(true, false, true) || !g.inputFocusBlocked || g.farmInputDirection() != protocol.DirectionStop {
			t.Fatal("held WASD resumed movement")
		}
	}
	if g.mmoFocusInput(true, true, false) || !g.inputFocusBlocked {
		t.Fatal("mouse still held")
	}
	if g.mmoFocusInput(true, false, false) || g.inputFocusBlocked {
		t.Fatal("release frame should be suppressed")
	}
	if !g.mmoFocusInput(true, false, true) {
		t.Fatal("fresh key press suppressed")
	}
}
