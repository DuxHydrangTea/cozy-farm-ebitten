//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

type mmoCadenceUI struct {
	owners   map[mmoCommandOwner]*client.CadenceTracker
	live     client.CadenceLease
	nextPoll time.Time
	busy     bool
}
type mmoCadenceResult struct {
	ticket client.CadenceTicket
	raw    []byte
	err    error
}

func (g *mmoShell) cadenceAdapter() (client.CadenceTransport, bool) {
	a, ok := g.api.(client.CadenceTransport)
	return a, ok
}
func (g *mmoShell) cadenceLive() (client.CadenceLease, bool) {
	a, ok := g.cadenceAdapter()
	if !ok || g.auth.AccessToken == "" {
		return client.CadenceLease{}, false
	}
	l, ok := a.CadenceLease()
	owner := g.commandOwner()
	return l, ok && l.Connection != 0 && l.AccountID == owner.account && l.FarmID == owner.farm && owner.account != "" && owner.farm != ""
}
func (g *mmoShell) cadenceTracker() *client.CadenceTracker {
	return g.cadence.owners[g.commandOwner()]
}
func (g *mmoShell) cadencePending() bool {
	t := g.cadenceTracker()
	return t != nil && t.Pending()
}
func isMMOTool(kind protocol.CommandType) bool {
	switch string(kind) {
	case "sow", "water", "harvest", "hoe", "clear", "strike_surface", "water_pattern":
		return true
	}
	return false
}

// Return true when a cadence-capable runtime owns this action, even if
// lease/tracker is unavailable. No fallback to direct M1 HTTP in M2.
func (g *mmoShell) beginCadence(q protocol.CommandRequest) bool {
	if _, ok := g.cadenceAdapter(); !ok {
		return false
	}
	l, ok := g.cadenceLive()
	if !ok || l.Generation == 0 {
		g.notice = "Chưa có kết nối nông trại để thao tác."
		return true
	}
	if g.cadence.owners == nil {
		g.cadence.owners = make(map[mmoCommandOwner]*client.CadenceTracker)
	}
	owner := g.commandOwner()
	t := g.cadence.owners[owner]
	if t == nil {
		t = &client.CadenceTracker{}
		g.cadence.owners[owner] = t
	}
	ticket, err := t.Begin(q, l)
	if err != nil {
		g.notice = "Còn thao tác chưa xác nhận."
		return true
	}
	g.cadence.live = l
	g.sendCadence(ticket)
	return true
}
func (g *mmoShell) sendCadence(ticket *client.CadenceTicket) {
	if ticket == nil || g.pending != nil {
		return
	}
	a, ok := g.cadenceAdapter()
	if !ok {
		return
	}
	l, ok := g.cadenceLive()
	if !ok || l != ticket.Lease {
		if t := g.cadenceTracker(); t != nil {
			t.Fail(*ticket)
		}
		g.notice = "Đã mất kết nối; cần kiểm tra lệnh cũ."
		return
	}
	copyTicket := *ticket
	copyTicket.Intent.Payload = bytes.Clone(ticket.Intent.Payload)
	g.cadence.busy = true
	g.commands.busy = true
	g.start(func(ctx context.Context) mmoResult {
		// Keep original ticket separate from the transport-owned copy.
		raw, err := a.SendCadence(ctx, copyTicket)
		return mmoResult{cadence: &mmoCadenceResult{ticket: *ticket, raw: bytes.Clone(raw), err: err}}
	})
}
func (g *mmoShell) finishCadence(r *mmoCadenceResult) {
	g.cadence.busy = false
	g.commands.busy = false
	t := g.cadenceTracker()
	if t == nil || r == nil {
		return
	}
	l, ok := g.cadenceLive()
	if !ok || l != r.ticket.Lease {
		t.Disconnect()
		g.notice = "Mất kết nối. Kiểm tra lại lệnh trên server."
		g.cadence.nextPoll = time.Now().Add(time.Second)
		return
	}
	if r.err != nil {
		t.Fail(r.ticket)
		g.notice = "Chưa nhận xác nhận. Chỉ kiểm tra lệnh cũ."
		g.cadence.nextPoll = time.Now().Add(time.Second)
		return
	}
	next, read, err := t.Accept(r.ticket, r.raw)
	if err != nil {
		g.notice = "Chưa xác minh được lệnh. Kiểm tra lại."
		g.cadence.nextPoll = time.Now().Add(time.Second)
		return
	}
	if read {
		if receipt, ok := t.Receipt(); ok {
			owner := g.commandOwner()
			if g.acknowledgedFloor == nil {
				g.acknowledgedFloor = make(map[mmoCommandOwner]int64)
			}
			g.acknowledgedFloor[owner] = max(g.acknowledgedFloor[owner], receipt.Revision)
			g.notice = "Server đã xử lý. Đang đồng bộ nông trại."
		} else {
			g.notice = "Lệnh đã kết thúc. Đang đồng bộ nông trại."
		}
		g.reconnect() // cadence Reading uses GET only.
		return
	}
	switch t.Phase() {
	case client.CadenceArmed:
		g.notice = "Đang giữ công cụ. Thả để thao tác."
		g.cadence.nextPoll = time.Now().Add(time.Second)
	case client.CadenceScheduled:
		g.notice = "Đã lên lịch thao tác; chờ kết quả server."
		wait := 250 * time.Millisecond
		if ack, ok := t.LastAck(); ok && ack.ImpactAt != nil {
			wait = max(wait, min(2*time.Second, ack.ImpactAt.Sub(ack.ServerTime)+100*time.Millisecond))
		}
		g.cadence.nextPoll = time.Now().Add(wait)
	default:
		g.notice = "Đang chờ server."
	}
	if next != nil {
		g.sendCadence(next)
	}
}

// Called even while an ARM/RELEASE request is in flight so a physical
// release or cancel edge cannot be lost behind a network round trip.
func (g *mmoShell) advanceCadence(release, escape bool) bool {
	t := g.cadenceTracker()
	if t == nil || !t.Pending() {
		return false
	}
	l, ok := g.cadenceLive()
	if !ok || g.cadence.live != l {
		t.Disconnect()
		if g.cadence.busy && g.pending != nil {
			g.cancel()
			g.cadence.busy = false
			g.commands.busy = false
		}
		g.cadence.live = l
		g.cadence.nextPoll = time.Now().Add(250 * time.Millisecond)
		if t.Phase() != client.CadenceReading {
			g.notice = "Mất kết nối. Cần kiểm tra lệnh cũ."
		}
	}
	if !ok {
		return escape && t.Phase() != client.CadenceReading
	}
	if escape {
		g.sendCadence(t.Cancel(l))
		return true
	}
	if release {
		g.sendCadence(t.Release(l))
	}
	if g.pending == nil && !g.cadence.nextPoll.After(time.Now()) {
		if ticket := t.Status(l); ticket != nil {
			g.cadence.nextPoll = time.Now().Add(time.Second)
			g.sendCadence(ticket)
		}
	}
	return false
}
func (g *mmoShell) cadenceReconnect() bool {
	t := g.cadenceTracker()
	if t == nil || !t.Pending() || t.Phase() == client.CadenceReading {
		return false
	}
	l, ok := g.cadenceLive()
	if !ok {
		g.notice = "Chờ kết nối farm; chưa thể kiểm tra lệnh."
		return true
	}
	if ticket := t.Status(l); ticket != nil {
		g.sendCadence(ticket)
	}
	return true
}
func (g *mmoShell) settleCadenceRead(revision int64) {
	t := g.cadenceTracker()
	if t == nil || t.Phase() != client.CadenceReading {
		return
	}
	receipt, committed := t.Receipt()
	l := client.CadenceLease{AccountID: g.auth.Account.ID, FarmID: g.auth.FarmID}
	if !t.ConfirmRead(l, revision) {
		return
	}
	if committed {
		g.notice = "Server đã xử lý thao tác."
		// Receipt was validated strictly by the tracker. Decode only
		// presentation quantity; never update the farm locally.
		var result struct {
			Quantity int `json:"quantity"`
		}
		if json.Unmarshal(receipt.Result, &result) == nil && result.Quantity > 0 {
			g.notice = fmt.Sprintf("Server đã thu +%d nông sản vào túi.", result.Quantity)
		}
	} else {
		g.notice = "Đã kiểm tra trạng thái server. Chọn thao tác mới."
	}
}
