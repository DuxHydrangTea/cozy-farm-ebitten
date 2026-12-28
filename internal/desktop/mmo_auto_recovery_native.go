//go:build !js

package desktop

import (
	"errors"
	"fmt"
	"hash/fnv"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

const mmoRecoveryMaxDelay = 8 * time.Second

// One UI-thread coordinator. It owns only scheduling and input quarantine;
// existing transport methods own the actual single pending worker/receipt.
type mmoAutoRecovery struct {
	owner               mmoCommandOwner
	epoch               uint64
	kind                string
	active, dispatching bool
	attempts, badData   uint8
	next                time.Time
}

func mmoRecoveryDelay(owner mmoCommandOwner, epoch uint64, attempt uint8) time.Duration {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s\x00%s\x00%d\x00%d", owner.account, owner.farm, epoch, attempt)
	capDelay := min(mmoRecoveryMaxDelay, 500*time.Millisecond<<min(attempt, 4))
	half := capDelay / 2
	return half + time.Duration(h.Sum64()%uint64(half/time.Millisecond+1))*time.Millisecond
}

// This only describes the existing authority that must be recovered. Fresh
// gameplay input never creates an intent from this path.
func (g *mmoShell) recoveryKind() string {
	if g.auth.AccessToken == "" {
		return ""
	}
	owner := g.commandOwner()
	if _, ok := g.fishingRecovery[owner]; ok {
		return "fish-receipt"
	}
	// Active fishing owns close/status until its exact handle is retired.
	if g.fishing.handle != nil {
		return ""
	}
	if _, ok := g.indoorUnresolved(); ok {
		return "indoor-receipt"
	}
	if _, ok := g.unresolved[owner]; ok || g.commands.retry != nil {
		return "command-receipt"
	}
	if g.indoor.mode == "recover" {
		return "indoor"
	}
	switch g.town.mode {
	case "recover_join":
		return "town:" + g.town.target
	case "recover_leave":
		return "town-farm"
	}
	if g.indoor.mode != "" || g.town.mode != "" {
		return ""
	}
	if t := g.cadenceTracker(); t != nil && t.Phase() == client.CadenceReading {
		return "cadence-read"
	}
	if g.preview == nil || g.refillAnomalyLocked() || g.movement.enabled && g.movement.socket == nil {
		return "farm"
	}
	if g.recovery.active && g.movement.enabled && g.movement.socket != nil {
		p, live := g.movement.socket.LatestPose()
		if !live {
			return "farm"
		}
		switch {
		case p.Revision > g.loaded.Farm.Revision:
			return "farm-match"
		case p.Revision < g.loaded.Farm.Revision:
			return "farm-wait"
		}
	}
	return ""
}

// Stop all modal input, but retain immutable command/fishing/indoor intents
// and the acknowledged/observed floors. An interrupted active catch keeps
// its own close path; callers don't invoke this with a live handle.
func (g *mmoShell) quarantineRecovery() {
	g.interruptMMOFarmView()
	g.clearMMOFarmView()
	g.closeMMOHelp()
	g.closeMMOFarmMap()
	g.closeMMOJournal()
	g.closeMMOShipping()
	g.closeMMOBuild()
	g.closeMMOProductive()
	if g.fishing.handle == nil {
		g.fishing = mmoFishingRuntime{}
	}
	g.townShop = mmoTownShop{}
	g.townMarket = mmoTownMarketUI{}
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
	// Modal presentation is untrusted during recovery even if the last
	// authenticated token hasn't changed. Cached renderer assets stay private.
	g.hideMMOPreview()
}
func (g *mmoShell) recoverySessionFailed(message string) {
	// Owner-specific unresolved UUID/floor ledgers deliberately survive
	// resetSession exactly as in explicit logout/re-login.
	g.cancel()
	g.resetSession()
	g.notice = message
}
func recoveryPermanent(err error) bool {
	if errors.Is(err, client.ErrIdentity) || client.IsUnauthenticated(err) {
		return true
	}
	var h *client.Error
	if !errors.As(err, &h) {
		return false
	}
	switch h.Status {
	case 400, 403, 404:
		// A transient proxy 4xx with an unknown outcome is not terminal
		// evidence. Only a recognized protocol rejection is permanent here.
		return h.Code != "HTTP_ERROR" && h.Code != ""
	}
	return false
}
func (g *mmoShell) recoveryObserve(v mmoResult) {
	if g.auth.AccessToken == "" || v.logout {
		return
	}
	// Existing specialized workers validate their own scoped results. Only
	// classify a failure here when the matching worker actually completed,
	// or an explicit owned read failed under this same owner.
	err := v.err
	if v.command != nil {
		err = v.command.ReadErr
		if err == nil && v.command.RetrySame {
			err = v.command.CommandErr
		}
	}
	if v.indoor != nil {
		err = v.indoor.err
		if o := v.indoor.furniture; o != nil {
			if o.ReadErr != nil {
				err = o.ReadErr
			} else if o.RetrySame {
				err = o.CommandErr
			}
		}
	}
	if v.town != nil {
		err = v.town.err
	}
	if v.farmView != nil {
		err = v.farmView.err
	}
	if v.fishing != nil {
		err = v.fishing.readErr
		if err == nil {
			err = v.fishing.err
		}
	}
	if v.cadence != nil {
		err = v.cadence.err
	}
	// Scoped survey/market/journal failures previously only closed a modal.
	// A real failed authenticated full read must also retire the old lease.
	if err != nil && (v.mapRead != nil || v.marketRead != nil || v.journalRead != nil) && g.fishing.handle == nil {
		g.invalidateMMOModeAuth()
		g.quarantineRecovery()
	}
	kind := g.recoveryKind()
	if kind == "" {
		return
	}
	if g.recovery.owner != g.commandOwner() || g.recovery.epoch != g.sessionEpoch {
		g.recovery = mmoAutoRecovery{owner: g.commandOwner(), epoch: g.sessionEpoch}
	}
	if err == nil && (v.town != nil && kind == g.recovery.kind || v.indoor != nil && kind == g.recovery.kind || v.farmView != nil && g.preview == nil || v.movementOpen && g.movement.socket == nil || v.mapRead == nil && v.marketRead == nil && v.journalRead == nil && v.command == nil && v.fishing == nil && v.cadence == nil && v.indoor == nil && v.town == nil && v.farmView == nil && g.preview == nil && g.pending == nil) {
		err = client.ErrResponse // install rejected floor/owner/wire envelope
	}
	if err == nil {
		return
	}
	if recoveryPermanent(err) {
		g.recoverySessionFailed("Phiên hoặc dữ liệu server không hợp lệ. Đăng nhập lại.")
		return
	}
	if errors.Is(err, client.ErrResponse) {
		g.recovery.badData++
		if g.recovery.badData >= 3 {
			g.recoverySessionFailed("Server trả dữ liệu không hợp lệ nhiều lần. Đăng nhập lại để xác minh.")
		}
	}
}

// A logout during automated recovery cancels the one worker and retires its
// returned resources without installing state. Retained owner UUID/floors
// survive resetSession, so a later login reconciles the same intent only.
func (g *mmoShell) logoutMMORecovery() {
	g.cancel()
	g.logout()
}

// Only called on Update (and deterministic tests); no timer goroutine.
// Existing status polling stays with active gameplay, not this coordinator.
func (g *mmoShell) tickMMORecovery(now time.Time) bool {
	g.drainMMOFarmView()
	r := &g.recovery
	if g.auth.AccessToken == "" {
		*r = mmoAutoRecovery{}
		return false
	}
	if r.owner != g.commandOwner() || r.epoch != g.sessionEpoch {
		*r = mmoAutoRecovery{owner: g.commandOwner(), epoch: g.sessionEpoch}
	}
	if g.pending != nil && !g.pending.backgroundView {
		return r.active
	}
	// An active fishing attempt must finish its exact handle close/status.
	if g.fishing.handle != nil {
		return false
	}
	// Detect leases even when Help/Map/other modals precede normal gameplay.
	if g.town.mode == "town" {
		g.pollTownStream()
	}
	if g.indoor.mode == "room" {
		if g.indoor.socket == nil {
			g.recoverIndoorView()
		} else if _, live := g.indoor.socket.LatestPose(); !live {
			g.recoverIndoorView()
		}
	}
	if g.indoor.mode == "" && g.town.mode == "" && g.movement.enabled && g.movement.socket != nil {
		if _, live := g.movement.socket.LatestPose(); !live {
			g.closeFarmMovement()
			g.hideMMOPreview()
		}
	}
	kind := g.recoveryKind()
	if kind == "town:" {
		g.recoverySessionFailed("Không xác định được kênh cũ. Đăng nhập lại để xác minh.")
		return true
	}
	if kind == "" {
		if r.active {
			if g.movement.socket != nil {
				if p, ok := g.movement.socket.LatestPose(); ok {
					g.acceptFarmPose(p)
				}
			}
			*r = mmoAutoRecovery{}
			g.farmNeutral = true
			g.town.requireNeutral = true
			g.indoor.neutral = true
			g.inputFocusBlocked = true
			return true // consume the transition frame
		}
		return false
	}
	if g.pending != nil && g.pending.backgroundView {
		g.interruptMMOFarmView()
	}
	if !r.active || r.kind != kind {
		r.active = true
		r.kind = kind
		r.attempts = 0
		r.next = now.Add(mmoRecoveryDelay(r.owner, r.epoch, 0))
		if kind != "farm-match" && kind != "farm-wait" {
			g.quarantineRecovery()
		} else if g.movement.socket != nil {
			g.movement.socket.SetDirection(protocol.DirectionStop)
		}
	}
	if g.pending != nil || g.farmView.retired != nil {
		return true
	}
	if r.next.IsZero() {
		r.next = now.Add(mmoRecoveryDelay(r.owner, r.epoch, r.attempts))
		return true
	}
	if now.Before(r.next) {
		return true
	}
	// Scope stays tied to the current owner/epoch and exact original
	// retained request; in-flight transition state is owned by g.pending.
	r.dispatching = true
	switch {
	case kind == "fish-receipt":
		g.sendFishingIntent(mmoFishingIntent{}, true)
	case kind == "indoor-receipt":
		if i, ok := g.indoorUnresolved(); ok {
			g.sendMMOIndoorFurniture(i, true)
		}
	case kind == "command-receipt":
		g.restoreUnresolvedCommand()
		g.retryMMOCommand()
	case kind == "indoor":
		g.beginMMOIndoorRecovery()
	case kind == "town-farm":
		// Only read/probe the intended returned farm. Never issue a fresh
		// Leave if the prior outcome is unknown.
		g.recoverFarmMode()
	case len(kind) > 5 && kind[:5] == "town:":
		// Existing exact same-channel membership recovery, not a fresh
		// gameplay action or an implicit switch to another channel.
		g.beginTownJoin(g.town.epoch, g.town.target, true)
	case kind == "cadence-read":
		g.startCadenceRead()
	case kind == "farm-match":
		if p, ok := g.movement.socket.LatestPose(); ok {
			g.lastRevision = max(g.lastRevision, p.Revision)
			g.hasRevision = true
			// Keep this stopped lease while reading its newer checkpoint.
			g.reconnect()
		}
	case kind == "farm-wait":
		if r.attempts >= 3 {
			g.closeFarmMovement()
			g.hideMMOPreview()
		}
	case kind == "farm":
		g.reconnect()
	}
	r.dispatching = false
	r.attempts = min(r.attempts+1, 8)
	r.next = time.Time{} // next delay starts after the current worker returns
	return true
}
