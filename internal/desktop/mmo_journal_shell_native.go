//go:build !js

package desktop

import (
	"context"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Scope is RAM-only and never sent as a command payload. Pointer + actual
// server generation prevents a same-mode replacement socket reusing a preview.
type mmoJournalScope struct {
	owner       mmoCommandOwner
	token, mode string
	epoch       uint64
	farm        *client.FarmSocket
	town        *client.TownConnection
	lease       client.FishingLease
}
type mmoJournalShell struct {
	ui         mmoJournalUI
	draw       mmoJournalContext
	scope      mmoJournalScope
	revision   int64
	readSerial uint64
	stopSeq    uint64
	readAt     time.Time
	read       *mmoJournalScope
}

func (g *mmoShell) journalSnapshotInstalled(revision int64, now time.Time) {
	j := &g.journal
	j.readSerial++
	j.readAt = now
	if j.ui.open && j.revision != revision {
		g.closeMMOJournal()
		g.notice = "Tiến trình đã đổi. F3 mở lại sổ."
	}
}
func (g *mmoShell) closeMMOJournal() {
	j := &g.journal
	if j.ui.open {
		j.ui.Close()
		g.inputFocusBlocked = true
		g.town.requireNeutral = true
	}
	j.scope = mmoJournalScope{}
	j.draw = mmoJournalContext{}
	// A read already in flight may refresh auth; let the dedicated result path
	// settle it safely, rather than abandon a refresh that rotated credentials.
}
func (g *mmoShell) journalScope() (mmoJournalScope, bool) {
	owner := g.commandOwner()
	q := mmoJournalScope{owner: owner, token: g.auth.AccessToken}
	if owner.account == "" || owner.farm == "" || q.token == "" || g.preview == nil || g.preview.s == nil ||
		g.preview.s.InTown() || g.preview.s.InInterior() || g.loaded.Profile.Account != g.auth.Account ||
		g.loaded.Profile.FarmID != owner.farm || g.loaded.Farm.FarmID != owner.farm || !g.hasRevision ||
		g.loaded.Farm.Revision != g.lastRevision || g.loaded.Farm.Revision < g.acknowledgedFloor[owner] {
		return q, false
	}
	switch g.town.mode {
	case "":
		if !g.movement.enabled || g.movement.socket == nil {
			return q, false
		}
		l, ok := g.movement.socket.CadenceLease()
		if !ok || l.AccountID != owner.account || l.FarmID != owner.farm {
			return q, false
		}
		q.mode = "farm"
		q.epoch = l.Connection
		q.farm = g.movement.socket
		q.lease.FarmGeneration = l.Generation
	case "town":
		t := &g.town
		if t.conn == nil || !t.hasFrame || t.frame.Generation != t.conn.Generation() || t.frame.Self.PublicActorID != t.joined.PublicActorID || !freshTownFrame(time.Now(), t.frame) {
			return q, false
		}
		l, ok := t.conn.FishingModeLease()
		if !ok || l.TownGeneration == 0 || l.FarmGeneration != 0 {
			return q, false
		}
		q.mode = "town"
		q.epoch = t.conn.Generation()
		q.town = t.conn
		q.lease = l
	default:
		return q, false
	}
	return q, true
}
func (g *mmoShell) journalFresh(now time.Time) bool {
	j := &g.journal
	f := g.loaded.Farm
	if j.readAt.IsZero() || now.Before(j.readAt) || f.ServerTime.Before(f.LastSimulatedAt) {
		return false
	}
	// This only disables stale actions; never synthesize State.Minutes.
	age := now.Sub(j.readAt)
	return age < 15*time.Second && f.ServerTime.Sub(f.LastSimulatedAt)+age < time.Minute
}
func (g *mmoShell) journalContext(now time.Time) mmoJournalContext {
	j := &g.journal
	scope, ok := g.journalScope()
	if !ok {
		return mmoJournalContext{}
	}
	c := mmoJournalContext{State: g.preview.s, Account: scope.owner.account, Farm: scope.owner.farm, Epoch: scope.epoch, ReadSerial: j.readSerial, Revision: g.loaded.Farm.Revision, Mode: scope.mode, NatureReady: g.loaded.Farm.NatureReady, LocalNatureReady: g.preview.collectionNatureReady, Fresh: g.journalFresh(now), Busy: g.pending != nil || g.commands.busy, Lease: scope.lease, Now: now}
	if scope.mode == "farm" {
		pose, l, live := scope.farm.StoppedWitness()
		c.Idle = g.loaded.Farm.ModeCommandsBound && live && l.Connection == scope.epoch && l.Generation == scope.lease.FarmGeneration && pose.Revision == c.Revision
		c.FarmPose = pose
	} else {
		c.TownFrame = g.town.frame
		_, stopped := g.townCommandProjection()
		c.Idle = stopped && c.TownFrame.Snapshot.Sequence > j.stopSeq
	}
	return c
}
func (g *mmoShell) journalCanOpen() bool {
	if g.helpBlocksInput() || g.farmMap.phase != "" || g.townMarket.open || g.townMarket.read != nil || g.fishingLocked() || g.indoor.mode != "" || g.townShop.open || g.pending != nil || g.commands.busy || g.commands.retry != nil || g.cadencePending() || g.cadenceVisualActive() || g.shipping.open || g.building.open || g.productive.open || g.refillAnomalyLocked() || g.inputFocusBlocked || g.journal.read != nil {

		return false
	}
	if _, pending := g.unresolved[g.commandOwner()]; pending {
		return false
	}
	if _, ok := g.api.(client.ModeCommandAPI); !ok || !g.loaded.Farm.ModeCommandsBound {
		return false
	}
	if g.town.panel != nil && g.town.panel.open {
		return false
	}
	_, ok := g.journalScope()
	return ok
}
func (g *mmoShell) beginMMOJournal(now time.Time) bool {
	if !g.journalCanOpen() {
		return false
	}
	scope, ok := g.journalScope()
	if !ok {
		return false
	}
	if !g.journal.ui.Open(g.journalContext(now)) {
		return false
	}
	g.journal.scope = scope
	g.journal.revision = g.loaded.Farm.Revision
	g.journal.stopSeq = g.town.frame.Snapshot.Sequence
	g.journal.draw = g.journalContext(now)
	g.clearMMOFarmView()
	return true
}

// E only after existing portal/shop priority; F3 Gần đây is the alternate
// route for counter residents and the community garden board.
func (g *mmoShell) openMMONearbySocial() bool {
	c := g.journalContext(time.Now())
	_, _, id, garden, ok := journalSocialProjection(c)
	if !ok || id == "" && !garden.NearBoard || !g.beginMMOJournal(time.Now()) {
		return false
	}
	g.journal.ui.tab = "nearby"
	g.journal.ui.focus = "tab:nearby"
	g.town.pump.set(protocol.DirectionStop)
	return true
}
func (g *mmoShell) startJournalRead(scope mmoJournalScope) {
	if g.pending != nil || g.journal.read != nil {
		return
	}
	a, api := g.auth, g.api
	q := scope
	g.journal.read = &q
	g.start(func(ctx context.Context) mmoResult {
		result := loadMMO(ctx, api, a)
		result.journalRead = &q
		return result
	})
}
func (g *mmoShell) finishJournalRead(result mmoResult) {
	j := &g.journal
	if result.journalRead == nil || j.read != result.journalRead {
		return
	}
	prior := *j.read
	j.read = nil
	// An authenticated refresh may rotate the bearer even after the user closed
	// the modal. Preserve the resulting session and retire the old socket.
	if g.commandOwner() != prior.owner || g.auth.AccessToken != prior.token {
		return
	}
	if result.auth.AccessToken == "" {
		g.resetSession()
		g.notice = "Phiên đã hết. Đăng nhập lại."
		return
	}
	if result.auth.Account != g.auth.Account || result.auth.FarmID != g.auth.FarmID {
		g.resetSession()
		g.notice = "Tài khoản không khớp."
		return
	}
	if result.auth.AccessToken != prior.token {
		g.closeMMOJournal()
		g.auth = result.auth
		if prior.mode == "town" {
			g.closeTownStream()
			g.town.mode = "recover_join"
			g.town.target = g.town.joined.ChannelID
			g.town.uncertain = true
		} else {
			g.closeFarmMovement()
		}
		g.notice = "Phiên đã đổi. Kết nối lại trước khi mở sổ."
		return
	}
	scope, ok := g.journalScope()
	if !ok || scope != prior {
		g.closeMMOJournal()
		return
	}
	if result.err != nil || result.state == nil || result.loaded.Profile.Account != g.auth.Account || result.loaded.Profile.FarmID != prior.owner.farm || result.loaded.Farm.FarmID != prior.owner.farm || result.loaded.Farm.Revision < max(g.lastRevision, g.acknowledgedFloor[prior.owner]) {
		g.closeMMOJournal()
		g.notice = "Không đồng bộ được sổ. F3 thử lại."
		return
	}
	// The read updates only the private snapshot, never opens a second actor.
	if g.installMMOSnapshot(result.loaded, result.state) && !g.journalFresh(time.Now()) {
		g.closeMMOJournal()
		g.notice = "Server chưa đồng bộ đủ thời gian. F3 thử lại."
	}
}
func mmoJournalPhysicalInput(inputReady bool) mmoJournalInput {
	x, y := e.CursorPosition()
	tap := inpututil.IsKeyJustPressed
	in := mmoJournalInput{Focused: inputReady && e.IsFocused(), X: x, Y: y, Cancel: tap(e.KeyEscape) || tap(e.KeyF3) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight), Activate: tap(e.KeyEnter) || tap(e.KeySpace), Down: inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), Up: inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft)}
	neutral := !mmoMovementInputDown() && !e.IsMouseButtonPressed(e.MouseButtonLeft) && !e.IsMouseButtonPressed(e.MouseButtonRight) && !e.IsKeyPressed(e.KeyF3) && !e.IsKeyPressed(e.KeyEscape) && !e.IsKeyPressed(e.KeyEnter) && !e.IsKeyPressed(e.KeySpace)
	moving := mmoMovementInputDown()
	for _, d := range []struct {
		k      e.Key
		b      e.StandardGamepadButton
		dx, dy int
	}{{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0}, {e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0}, {e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1}, {e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1}} {
		if tap(d.k) || farmPadTap(d.b) {
			in.DX, in.DY = d.dx, d.dy
		}
	}
	for _, id := range e.AppendGamepadIDs(nil) {
		if !e.IsStandardGamepadLayoutAvailable(id) {
			continue
		}
		in.Activate = in.Activate || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonRightBottom)
		in.Cancel = in.Cancel || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonRightRight)
		for _, b := range []e.StandardGamepadButton{e.StandardGamepadButtonLeftLeft, e.StandardGamepadButtonLeftRight, e.StandardGamepadButtonLeftTop, e.StandardGamepadButtonLeftBottom, e.StandardGamepadButtonRightBottom, e.StandardGamepadButtonRightRight} {
			if e.IsStandardGamepadButtonPressed(id, b) {
				neutral = false
				if b == e.StandardGamepadButtonLeftLeft || b == e.StandardGamepadButtonLeftRight || b == e.StandardGamepadButtonLeftTop || b == e.StandardGamepadButtonLeftBottom {
					moving = true
				}
			}
		}
	}
	if moving {
		in.Activate = false
		in.Up = false
	}
	in.Neutral = neutral
	return in
}
func (g *mmoShell) updateMMOJournal(inputReady bool, now time.Time) bool {
	j := &g.journal
	if !j.ui.open {
		if !inputReady || !inpututil.IsKeyJustPressed(e.KeyF3) || !g.beginMMOJournal(now) {
			return false
		}
		// The opening edge cannot close or activate the same modal.
		if j.scope.farm != nil {
			j.scope.farm.SetDirection(protocol.DirectionStop)
		}
		if j.scope.town != nil {
			g.town.pump.set(protocol.DirectionStop)
		}
		return true
	}
	if j.scope.farm != nil {
		if pose, ok := j.scope.farm.LatestPose(); ok {
			g.acceptFarmPose(pose)
		}
		j.scope.farm.SetDirection(protocol.DirectionStop)
	} else {
		g.town.pump.set(protocol.DirectionStop)
		g.pollTownStream()
	}
	scope, ok := g.journalScope()
	if !ok || scope != j.scope || g.loaded.Farm.Revision != j.revision {
		g.closeMMOJournal()
		return true
	}
	c := g.journalContext(now)
	j.draw = c
	in := mmoJournalPhysicalInput(inputReady)
	if inputReady && in.Cancel && j.read != nil {
		g.closeMMOJournal()
		return true
	}
	intent, need := j.ui.Update(in, c)
	if !j.ui.open {
		g.closeMMOJournal()
		g.inputFocusBlocked = true
		g.town.requireNeutral = true
		return true
	}
	if intent != nil {
		g.submitMMOJournalIntent(scope, c, intent)
		return true
	}
	if need && inputReady && g.pending == nil && j.read == nil {
		g.startJournalRead(scope)
	}
	return true
}

// Caller only passes an intent emitted from the modal's exact confirmation.
func (g *mmoShell) submitMMOJournalIntent(scope mmoJournalScope, c mmoJournalContext, intent *mmoJournalIntent) bool {
	if intent == nil || !g.journal.ui.open || scope != g.journal.scope {
		return false
	}
	switch intent.Type {
	case protocol.CommandResidentStory, protocol.CommandResidentPin, protocol.CommandCollectionClaim:
	case protocol.CommandCollectionObserve, protocol.CommandResidentGreet, protocol.CommandResidentGift, protocol.CommandGardenDonate, protocol.CommandGardenClaim, protocol.CommandGardenInauguration:
		if scope.mode != "town" {
			return false
		}
	default:
		return false
	}
	// Recheck the actual atomic witness immediately before the shared sender.
	next := g.journalContext(time.Now())
	if next.key() != c.key() || !next.writeReady() || intent.Revision != next.Revision || (journalTownAction(intent.Type) && intent.Lease != next.Lease) {
		g.notice = "Vị trí hoặc dữ liệu đã đổi. F3 mở lại."
		g.closeMMOJournal()
		return false
	}
	q, err := client.NewNonToolCommand(intent.Revision, intent.Type, intent.Payload)
	if err != nil {
		g.closeMMOJournal()
		g.notice = "Không tạo được yêu cầu."
		return false
	}
	// Do not set focusBlocked before sender's own guard. Close presentation
	// only, sender owns the exact UUID, receipt and mode-aware reconciliation.
	g.journal.ui.Close()
	g.journal.scope = mmoJournalScope{}
	g.journal.draw = mmoJournalContext{}
	if scope.mode == "town" {
		g.sendTownCommand(q)
	} else {
		g.sendFarmCommand(q)
	}
	g.town.requireNeutral = true
	return g.pending != nil
}
func (g *mmoShell) drawMMOJournal(screen *e.Image) {
	if g.journal.ui.open {
		g.journal.ui.Draw(screen, g.preview, g.journal.draw)
	}
}
