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
	case client.CadenceStatus:
		if m.absent {
			ack.Phase = "not_pending"
			return json.Marshal(ack)
		}
		return json.Marshal(protocol.CommandResponse{Revision: t.Intent.ExpectedRevision + 1, ServerTime: now, Result: json.RawMessage(`{"affected":1,"item_id":32,"quantity":100}`)})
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
