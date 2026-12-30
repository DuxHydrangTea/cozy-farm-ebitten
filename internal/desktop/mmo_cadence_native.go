//go:build !js

package desktop

import (
	"bytes"
	"context"
	"cozyfarm.local/golang/internal/actors"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

type mmoCadenceUI struct {
	owners        map[mmoCommandOwner]*client.CadenceTracker
	live          client.CadenceLease
	nextPoll      time.Time
	cooldownOwner mmoCommandOwner
	cooldownUntil time.Time
	busy          bool
	visual        mmoCadenceVisual
	feel          mmoCadenceFeel
}

// Only an accepted scheduled ACK starts a cosmetic swing. No crop
// particle/reward, local Use or economy mutation is generated.
type mmoCadenceVisual struct {
	id     string
	action actors.Action
	start  time.Time
	dir    r.Cell
}

func (v mmoCadenceVisual) pose(now time.Time) (*toolSwing, bool) {
	if v.id == "" {
		return nil, false
	}
	d := now.Sub(v.start)
	if d < 0 {
		d = 0
	}
	if d >= 400*time.Millisecond {
		return nil, false
	}
	return &toolSwing{action: v.action, tick: int(d * 60 / time.Second)}, true
}
func (g *mmoShell) cadenceVisualActive() bool { _, ok := g.cadence.visual.pose(time.Now()); return ok }
func (g *mmoShell) startCadenceVisual(t *client.CadenceTracker) {
	a, ok := t.LastAck()
	if !ok || a.ImpactAt == nil || a.Phase != "scheduled" || g.cadence.visual.id == a.RequestID {
		return
	}
	q, ok := t.Intent()
	if !ok {
		return
	}
	w := g.cadence.feel.pending
	if w.id != a.RequestID || w.kind != q.Type || !g.feelScope(w) {
		return
	}
	action := actors.Till
	delay := time.Second / 15
	switch q.Type {
	case protocol.CommandSow:
		action = actors.Sow
		delay = 4 * time.Second / 15
	case protocol.CommandWater:
		action = actors.Water
		delay = 2 * time.Second / 15
	case protocol.CommandHarvest:
		action = actors.Harvest
		delay = 2 * time.Second / 15
	case protocol.CommandClear:
		action = actors.Chop
	case protocol.CommandStrikeSurface:
		action = actors.Mine
	}
	dir := w.dir
	// Server's relative time selects presentation phase only. It never
	// determines command success, charge or local production.
	start := time.Now().Add(a.ImpactAt.Sub(a.ServerTime) - delay)
	g.cadence.visual = mmoCadenceVisual{id: a.RequestID, action: action, start: start, dir: dir}
}

type mmoCadenceResult struct {
	ticket client.CadenceTicket
	raw    []byte
	err    error
}

func (g *mmoShell) cadenceAdapter() (client.CadenceTransport, bool) {
	if g.movement.actions != nil {
		return g.movement.actions, true
	}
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
	if g.helpBlocksInput() {
		return true
	}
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
	if g.cadence.cooldownOwner == owner && time.Now().Before(g.cadence.cooldownUntil) {
		g.notice = "Công cụ đang hồi."
		return true
	}
	t := g.cadence.owners[owner]
	if t == nil {
		t = &client.CadenceTracker{}
		g.cadence.owners[owner] = t
	}
	var surface client.SurfaceReceiptWitness
	if q.Type == protocol.CommandStrikeSurface {
		var target protocol.TilePayload
		if json.Unmarshal(q.Payload, &target) != nil {
			return true
		}
		if s, ok := g.preview.s.SurfaceResourceAt(r.At(target.Row, target.Col)); ok {
			surface = client.SurfaceReceiptWitness{ItemID: int(s.Item), Quantity: s.Quantity}
		}
	}
	ticket, err := t.BeginWithSurface(q, l, surface)
	if err != nil {
		g.notice = "Còn thao tác chưa xác nhận."
		return true
	}
	g.cadence.live = l
	g.captureCadenceFeel(q, l)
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
		g.cadence.visual = mmoCadenceVisual{}
		g.clearCadenceFeel()
		g.notice = "Đã mất kết nối; cần kiểm tra lệnh cũ."
		return
	}
	copyTicket := *ticket
	copyTicket.Intent.Payload = bytes.Clone(ticket.Intent.Payload)
	g.cadence.busy = true
	g.commands.busy = true
	socket, prior := g.movement.socket, g.loaded
	g.start(func(ctx context.Context) mmoResult {
		if socket != nil && socket.CadenceDeltaEnabled() {
			socket.PrepareCadenceDelta(copyTicket, prior)
		}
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
		g.cadence.visual = mmoCadenceVisual{}
		g.clearCadenceFeel()
		g.notice = "Mất kết nối. Kiểm tra lại lệnh trên server."
		g.cadence.nextPoll = time.Now().Add(time.Second)
		return
	}
	if r.err != nil {
		g.cadence.visual = mmoCadenceVisual{}
		g.clearCadenceFeel()
		if t.RejectArm(r.ticket, r.err) {
			g.cadence.nextPoll = time.Time{}
			g.notice = "Không thể sử dụng công cụ tại đây."
			var failure *client.ActionFailure
			if errors.As(r.err, &failure) {
				switch failure.Code {
				case "ACTION_COOLDOWN":
					// Advisory only; a skewed wall clock cannot freeze the
					// player or deny tools for longer than one swing.
					now := time.Now()
					g.cadence.cooldownOwner = g.commandOwner()
					g.cadence.cooldownUntil = now.Add(max(0, min(400*time.Millisecond, failure.RetryAt.Sub(now))))
					g.notice = "Công cụ đang hồi."
				case "ACTION_BUSY":
					g.notice = "Server đang xử lý thao tác khác."
				case "BAG_FULL":
					g.notice = "Túi đồ đã đầy."
				}
			}
			return
		}
		t.Fail(r.ticket)
		if errors.Is(r.err, client.ErrActionLeaseExhausted) {
			// Invalidate the actual old socket before reauth/read/new
			// lease. The tracker remains unresolved and only statuses
			// the same UUID; it never auto-arms after reconnect.
			g.closeFarmMovement()
			g.notice = "Phiên thao tác đã đầy. Đang kết nối lại để kiểm tra lệnh cũ."
			// Shared coordinator will establish a new verified lease.
			return
		}
		g.notice = "Chưa nhận xác nhận. Chỉ kiểm tra lệnh cũ."
		var actionErr *client.ActionFailure
		if errors.As(r.err, &actionErr) && actionErr.Code == "ACTION_COOLDOWN" {
			g.notice = "Công cụ đang hồi. Kiểm tra lại lệnh cũ."
		}
		g.cadence.nextPoll = time.Now().Add(time.Second)
		return
	}
	next, read, err := t.Accept(r.ticket, r.raw)
	if err != nil {
		g.cadence.visual = mmoCadenceVisual{}
		g.clearCadenceFeel()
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
			g.cadence.visual = mmoCadenceVisual{}
			g.clearCadenceFeel()
			g.notice = "Lệnh đã kết thúc. Đang đồng bộ nông trại."
		}
		g.startCadenceRead() // known terminal: verified delta or authoritative GET.
		return
	}
	switch t.Phase() {
	case client.CadenceArmed:
		g.captureWaterChargePreview(t, r.ticket, time.Now())
		g.notice = "Đang giữ công cụ. Thả để thao tác."
		g.cadence.nextPoll = time.Now().Add(time.Second)
	case client.CadenceScheduled:
		g.startCadenceVisual(t)
		g.notice = "Đã lên lịch thao tác; chờ kết quả server."
		wait := 250 * time.Millisecond
		slack := 100 * time.Millisecond
		if g.movement.socket.CadenceDeltaAwaitingForTracker(t) {
			slack = 250 * time.Millisecond
		}
		if ack, ok := t.LastAck(); ok && ack.ImpactAt != nil {
			wait = max(wait, min(2*time.Second, ack.ImpactAt.Sub(ack.ServerTime)+slack))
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
		g.cadence.visual = mmoCadenceVisual{}
		g.clearCadenceFeel()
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
		g.cadence.visual = mmoCadenceVisual{}
		g.clearCadenceFeel()
		g.sendCadence(t.Cancel(l))
		return true
	}
	if release {
		g.cadence.feel.water = mmoWaterChargePreview{}
		g.sendCadence(t.Release(l))
	}
	receiptReady := g.movement.socket.CadenceReceiptReadyForTracker(t)
	if g.pending == nil && (receiptReady || !g.cadence.nextPoll.After(time.Now())) {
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
		// Reauthenticate/read and establish a new actual farm socket,
		// then only status the retained UUID. Never synthesize a lease.
		if g.movement.enabled {
			return false
		}
		g.notice = "Chờ kết nối farm; chưa thể kiểm tra lệnh."
		return true
	}
	if ticket := t.Status(l); ticket != nil {
		g.sendCadence(ticket)
	}
	return true
}
func (g *mmoShell) startCadenceRead() {
	if g.pending != nil || g.auth.AccessToken == "" {
		return
	}
	a, api, prior := g.auth, g.api, g.loaded
	delta, scope := g.takeCadenceDelta()
	g.commands.busy = true
	g.start(func(ctx context.Context) mmoResult {
		if delta != nil && scope != nil {
			if loaded, e := delta.Apply(a, prior); e == nil && ctx.Err() == nil {
				if state, e := decodeMMOFarm(loaded.Farm); e == nil && ctx.Err() == nil {
					return mmoResult{auth: a, loaded: loaded, state: state, cadenceRead: true, cadenceDelta: scope}
				}
			}
		}
		// Patch failure does not discard the exact known receipt or retry ARM.
		res := loadMMOAfterVerifiedProfile(ctx, api, a, prior)
		res.cadenceRead = true
		return res
	})
	g.notice = "Server đã kết thúc lệnh. Đang đồng bộ…"
}

func (g *mmoShell) settleCadenceRead(revision int64) {
	t := g.cadenceTracker()
	if t == nil || t.Phase() != client.CadenceReading {
		return
	}
	receipt, committed := t.Receipt()
	intent, _ := t.Intent()
	l := client.CadenceLease{AccountID: g.auth.Account.ID, FarmID: g.auth.FarmID}
	if !t.ConfirmRead(l, revision) {
		return
	}
	if committed {
		g.commitCadenceFeel(intent, receipt, revision, time.Now())
		g.notice = "Server đã xử lý thao tác."
		// Receipt was validated strictly by the tracker. Decode only
		// presentation quantity; never update the farm locally.
		var result struct {
			Affected int `json:"affected"`
			ItemID   int `json:"item_id"`
			Quantity int `json:"quantity"`
		}
		if json.Unmarshal(receipt.Result, &result) == nil {
			switch intent.Type {
			case protocol.CommandSow:
				g.notice = "Server đã gieo hạt."
			case protocol.CommandWater:
				g.notice = fmt.Sprintf("Server đã tưới %d ô.", result.Affected)
			case protocol.CommandHoe:
				g.notice = fmt.Sprintf("Server đã cuốc %d ô.", result.Affected)
			case protocol.CommandHarvest:
				g.notice = fmt.Sprintf("Server đã thu +%d nông sản vào túi.", result.Quantity)
			case protocol.CommandClear, protocol.CommandStrikeSurface:
				if result.Quantity > 0 {
					g.notice = fmt.Sprintf("Server đã nhận +%d %s.", result.Quantity, r.FarmItem(result.ItemID).Name())
				} else {
					g.notice = "Server đã xác nhận tác động."
				}
			}
		}
	} else {
		g.clearCadenceFeel()
		g.notice = "Đã kiểm tra trạng thái server. Chọn thao tác mới."
	}
}
