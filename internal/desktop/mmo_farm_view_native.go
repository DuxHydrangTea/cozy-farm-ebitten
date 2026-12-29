//go:build !js

package desktop

import (
	"bytes"
	"context"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Focused idle keeps real UTC crop/animal progression current. Movement and
// every durable command/transition continue to use their existing full reads.
const mmoFarmViewInterval = 20 * time.Second
const mmoFarmViewPoseFreshness = time.Second

type mmoFarmViewUI struct {
	next             time.Time
	anchor           mmoFarmViewAnchor
	ackWaitSince     time.Time
	proof            *client.ValidatedFarmView
	request          *mmoFarmViewRequest
	keys             []e.Key
	epoch            uint64
	quiet            bool
	retired          *mmoPending
	interruptedFrame int
}

// Timer identity deliberately excludes volatile ACK/tick numbers. A change
// of owner, stream, scope/floor or actual feet restarts the idle interval.
type mmoFarmViewAnchor struct {
	socket  *client.FarmSocket
	owner   *r.State
	auth    client.Auth
	profile client.Profile
	scope   client.FarmViewScope
	x, y    float64
	facing  protocol.Direction
}

func (g *mmoShell) farmViewAnchor(scope client.FarmViewScope, p client.FarmPose) mmoFarmViewAnchor {
	return mmoFarmViewAnchor{g.movement.socket, g.preview.s, g.auth, g.loaded.Profile, scope, p.X, p.Y, p.Facing}
}
func (g *mmoShell) resetFarmViewTimer() {
	g.farmView.next = time.Time{}
	g.farmView.anchor = mmoFarmViewAnchor{}
	g.farmView.ackWaitSince = time.Time{}
}

type mmoFarmViewRequest struct {
	api                    *client.HTTP
	auth                   client.Auth
	profile                client.Profile
	socket                 *client.FarmSocket
	owner                  *r.State
	scope                  client.FarmViewScope
	proof                  *client.ValidatedFarmView
	revision               int64
	observed               time.Time
	modeBound, natureReady bool
	epoch                  uint64
	pose                   client.FarmPose
}
type mmoFarmViewResult struct {
	request *mmoFarmViewRequest
	view    client.FarmViewResult
	state   *r.State
	err     error
}

func (g *mmoShell) clearMMOFarmView() {
	// Preserve the canceled-worker drain across auth/mode changes. No new
	// periodic request may start until that worker has actually completed.
	v := &g.farmView
	*v = mmoFarmViewUI{epoch: v.epoch + 1, retired: v.retired, keys: v.keys[:0], interruptedFrame: v.interruptedFrame}
}

// Cancel/detach only a background GET, before polling its result. A canceled
// read may already have committed server catch-up: the foreground command
// still passes the authoritative account gate, live lease and revision CAS.
// It is never replayed automatically and an old read cannot install state.
// The retired result channel is buffered; drain on later frames, with no
// second periodic GET while that worker is still returning.
func (g *mmoShell) interruptMMOFarmView() {
	if p := g.pending; p != nil && p.backgroundView {
		p.cancel()
		g.pending = nil
		g.farmView.retired = p
		g.clearMMOFarmView()
		g.farmView.interruptedFrame = g.frame
	}
}
func (g *mmoShell) farmViewPreemptedThisFrame() bool {
	return g.frame != 0 && g.farmView.interruptedFrame == g.frame
}
func (g *mmoShell) drainMMOFarmView() {
	if p := g.farmView.retired; p != nil {
		select {
		case <-p.done:
			g.farmView.retired = nil
		default:
		}
	}
}
func (g *mmoShell) quietFarmView(now time.Time) (client.FarmViewScope, bool) {
	scope, _, valid := g.quietFarmViewWitness(now, false)
	return scope, valid
}

// scheduleOnly permits ONLY an already acknowledged stop run with a repeated
// Stop pending. This advisory witness is never used to dispatch or install.
func (g *mmoShell) quietFarmViewWitness(now time.Time, scheduleOnly bool) (client.FarmViewScope, client.FarmPose, bool) {
	scope, p, valid := g.farmViewWitness(now, scheduleOnly)
	if !valid {
		return client.FarmViewScope{}, client.FarmPose{}, false
	}
	_, unresolved := g.unresolved[g.commandOwner()]
	preview := g.preview
	if g.helpBlocksInput() || g.farmMap.phase != "" || p.Moving || g.inputFocusBlocked || g.indoor.mode != "" || g.fishingLocked() || g.shipping.open || g.shipping.armed || g.journal.ui.open || g.journal.read != nil || g.townShop.open || g.townMarket.open || g.townMarket.read != nil || g.productive.open || g.building.open || g.building.review != nil || g.building.source != nil || g.building.specialSource != nil || g.refillAnomalyLocked() || g.commands.busy || g.commands.retry != nil || unresolved || g.cadencePending() || g.cadenceVisualActive() ||
		preview.fishingModal() || preview.fishing.selected || preview.fishingOtherModal() {
		return client.FarmViewScope{}, client.FarmPose{}, false
	}
	return scope, p, true
}
func (g *mmoShell) sameFarmViewPose(q *mmoFarmViewRequest, p client.FarmPose) bool {
	return q != nil && q.socket != nil && g.movement.socket == q.socket && !p.Moving && p.Generation == q.pose.Generation && p.X == q.pose.X && p.Y == q.pose.Y && p.Facing == q.pose.Facing
}
func (g *mmoShell) sameIdleFarmPose(q *mmoFarmViewRequest) bool {
	if q == nil || q.socket == nil || g.movement.socket != q.socket {
		return false
	}
	p, _, ok := q.socket.StoppedWitness()
	return ok && g.sameFarmViewPose(q, p)
}

// Bound a transient repeated Stop ACK wait. A stale ACK cannot keep a request
// alive indefinitely even when the server continues broadcasting fresh poses.
func (g *mmoShell) withinFarmViewACKWait(now time.Time) bool {
	if g.farmView.ackWaitSince.IsZero() {
		g.farmView.ackWaitSince = now
	}
	return !now.Before(g.farmView.ackWaitSince) && now.Sub(g.farmView.ackWaitSince) < mmoFarmViewPoseFreshness
}

// The scheduler may wait for an ACK but not after hard invalidation. The
// current scope's floor may rise due to the in-flight GET itself; the strict
// full/unchanged receipt-path still reconciles that floor at installation.
func (g *mmoShell) canWaitFarmViewACK(now time.Time) bool {
	q := g.farmView.request
	if !g.farmView.quiet || q == nil || q.epoch != g.farmView.epoch || g.api != q.api || g.auth != q.auth || g.loaded.Profile != q.profile || g.preview == nil || g.preview.s != q.owner || g.loaded.Farm.Revision != q.revision || !g.loaded.Farm.ServerTime.Equal(q.observed) || g.loaded.Farm.ModeCommandsBound != q.modeBound || g.loaded.Farm.NatureReady != q.natureReady || g.farmView.proof != q.proof {
		return false
	}
	scope, p, safe := g.quietFarmViewWitness(now, true)
	return safe && scope.Connection == q.scope.Connection && scope.Generation == q.scope.Generation && g.sameFarmViewPose(q, p) && g.withinFarmViewACKWait(now)
}

// Called before poll, before movement or any new foreground input dispatch.
// A gesture or lost focus wins even over a buffered valid full response.
// A repeated Stop in flight only delays installation until strict ACK returns.
func (g *mmoShell) prePollMMOFarmView(now time.Time, physicalQuiet bool) {
	g.drainMMOFarmView()
	g.farmView.quiet = physicalQuiet && !g.inputFocusBlocked
	if p := g.pending; p != nil && p.backgroundView {
		_, pose, strict := g.quietFarmViewWitness(now, false)
		if !g.farmView.quiet || (strict && !g.sameFarmViewPose(g.farmView.request, pose)) || (!strict && !g.canWaitFarmViewACK(now)) {
			g.interruptMMOFarmView()
		} else if strict {
			g.farmView.ackWaitSince = time.Time{}
		}
	}
	if !physicalQuiet || g.inputFocusBlocked {
		g.resetFarmViewTimer()
	}
}

func (g *mmoShell) farmViewScope(now time.Time) (client.FarmViewScope, bool) {
	scope, _, valid := g.farmViewWitness(now, false)
	return scope, valid
}
func (g *mmoShell) farmViewWitness(now time.Time, scheduleOnly bool) (client.FarmViewScope, client.FarmPose, bool) {
	m := &g.movement
	if !m.enabled || m.socket == nil || !m.hasPose || g.preview == nil || g.preview.s == nil || g.townBlocksFarm() || g.preview.s.InTown() || g.preview.s.InInterior() || m.at.IsZero() || now.Before(m.at) || now.Sub(m.at) > mmoFarmViewPoseFreshness {
		return client.FarmViewScope{}, client.FarmPose{}, false
	}
	var p client.FarmPose
	var l client.CadenceLease
	var live bool
	if scheduleOnly {
		p, l, live = m.socket.IdleReadScheduleWitness()
	} else {
		p, l, live = m.socket.StoppedWitness()
	}
	if !live || l.AccountID != g.auth.Account.ID || l.FarmID != g.auth.FarmID || p.Generation != l.Generation || m.pose.Generation != l.Generation || l.Connection == 0 || l.Generation == 0 || g.loaded.Profile.Account != g.auth.Account || g.loaded.Profile.FarmID != g.auth.FarmID || g.loaded.Profile.AppearanceID != protocol.DefaultAppearanceKey || g.loaded.Farm.FarmID != g.auth.FarmID {
		return client.FarmViewScope{}, client.FarmPose{}, false
	}
	floor := max(g.loaded.Farm.Revision, g.lastRevision, g.acknowledgedFloor[g.commandOwner()], p.Revision)
	return client.FarmViewScope{Mode: client.FarmViewFarm, Connection: l.Connection, Generation: l.Generation, RevisionFloor: floor}, p, true
}
func (g *mmoShell) farmViewIdle(inputReady bool) bool {
	if !inputReady {
		return false
	}
	g.farmView.keys = inpututil.AppendPressedKeys(g.farmView.keys[:0])
	if len(g.farmView.keys) != 0 {
		return false
	}
	g.farmView.keys = inpututil.AppendJustReleasedKeys(g.farmView.keys[:0])
	if len(g.farmView.keys) != 0 {
		return false
	}
	for _, button := range []e.MouseButton{e.MouseButtonLeft, e.MouseButtonRight, e.MouseButtonMiddle} {
		if e.IsMouseButtonPressed(button) || inpututil.IsMouseButtonJustReleased(button) {
			return false
		}
	}
	x, y := e.Wheel()
	return x == 0 && y == 0
}
func (g *mmoShell) tickMMOFarmView(now time.Time, idle bool) {
	g.prePollMMOFarmView(now, idle)
	api, ok := g.api.(*client.HTTP)
	if !ok || g.pending != nil || g.farmView.request != nil || g.farmView.retired != nil {
		return
	}
	scope, p, strict := g.quietFarmViewWitness(now, false)
	if !g.farmView.quiet {
		g.resetFarmViewTimer()
		return
	}
	if !strict {
		// Only retain an existing timer for the exact same idle anchor.
		// Start/dispatch always requires a fully ACKed Stop.
		advisory, pose, safe := g.quietFarmViewWitness(now, true)
		if safe && advisory.RevisionFloor == g.loaded.Farm.Revision && pose.Revision == g.loaded.Farm.Revision &&
			!g.farmView.next.IsZero() && g.farmView.anchor == g.farmViewAnchor(advisory, pose) && g.withinFarmViewACKWait(now) {
			return
		}
		g.resetFarmViewTimer()
		g.farmView.proof = nil
		return
	}
	g.farmView.ackWaitSince = time.Time{}
	if scope.RevisionFloor != g.loaded.Farm.Revision || p.Revision != g.loaded.Farm.Revision {
		g.resetFarmViewTimer()
		g.farmView.proof = nil
		return
	}
	anchor := g.farmViewAnchor(scope, p)
	if g.farmView.next.IsZero() || g.farmView.anchor != anchor {
		if g.farmView.anchor != (mmoFarmViewAnchor{}) && g.farmView.anchor != anchor {
			g.farmView.proof = nil
		}
		g.farmView.anchor = anchor
		g.farmView.next = now.Add(mmoFarmViewInterval)
		return
	}
	if now.Before(g.farmView.next) {
		return
	}
	q := &mmoFarmViewRequest{api: api, auth: g.auth, profile: g.loaded.Profile, socket: g.movement.socket, owner: g.preview.s, scope: scope, proof: g.farmView.proof, revision: g.loaded.Farm.Revision, observed: g.loaded.Farm.ServerTime, modeBound: g.loaded.Farm.ModeCommandsBound, natureReady: g.loaded.Farm.NatureReady, epoch: g.farmView.epoch, pose: p}
	g.farmView.request = q
	g.farmView.next = now.Add(mmoFarmViewInterval)
	g.startPending(func(ctx context.Context) mmoResult {
		v, err := api.FarmView(ctx, q.auth, q.scope, q.proof)
		out := &mmoFarmViewResult{request: q, view: v, err: err}
		if err == nil {
			if full, ok := v.Full(); ok {
				out.state, out.err = decodeMMOFarm(full)
			}
		}
		return mmoResult{farmView: out}
	})
	g.pending.backgroundView = true
}

func (g *mmoShell) finishMMOFarmView(out *mmoFarmViewResult, now time.Time) {
	scope, p, live := g.quietFarmViewWitness(now, false)
	g.finishMMOFarmViewWitness(out, now, scope, p, live)
}

func (g *mmoShell) finishMMOFarmViewWitness(out *mmoFarmViewResult, now time.Time, scope client.FarmViewScope, pose client.FarmPose, live bool) {
	if out == nil || out.request == nil || g.farmView.request != out.request || out.request.epoch != g.farmView.epoch || !g.farmView.quiet {
		return
	}
	q := out.request
	g.farmView.request = nil
	g.farmView.next = now.Add(mmoFarmViewInterval)
	_, unresolved := g.unresolved[g.commandOwner()]
	if g.commands.busy || g.commands.retry != nil || unresolved || g.cadencePending() || !live || !g.sameFarmViewPose(q, pose) || g.inputFocusBlocked || g.api != q.api || g.auth != q.auth || g.loaded.Profile != q.profile || g.movement.socket != q.socket || g.preview.s != q.owner || scope.Connection != q.scope.Connection || scope.Generation != q.scope.Generation || g.loaded.Farm.Revision != q.revision || !g.loaded.Farm.ServerTime.Equal(q.observed) || g.loaded.Farm.ModeCommandsBound != q.modeBound || g.loaded.Farm.NatureReady != q.natureReady || g.farmView.proof != q.proof {
		g.clearMMOFarmView()
		return
	}
	fail := func(err error) {
		// No conditional retry or token refresh. Lock actual movement and
		// preview; the existing explicit reconnect performs a full Me/Farm.
		g.clearMMOFarmView()
		g.closeFarmMovement()
		g.hideMMOPreview()
		g.notice = mmoNotice(err)
	}
	if out.err != nil {
		fail(out.err)
		return
	}
	old := g.loaded.Farm
	if _, ok := out.view.Unchanged(); ok {
		if scope.RevisionFloor != q.scope.RevisionFloor {
			// A newer live checkpoint is already known. Leave the normal
			// movement-triggered full read to reconcile; never lower floor.
			g.clearMMOFarmView()
			return
		}
		proof, err := out.view.AcceptUnchanged(q.api, g.auth, scope, q.proof, func(m protocol.FarmUnchangedResponse) error {
			if m.FarmID != old.FarmID || m.SchemaVersion != old.SchemaVersion || m.Revision != old.Revision || !m.LastSimulatedAt.Equal(old.LastSimulatedAt) || m.ServerTime.Before(old.ServerTime) {
				return client.ErrResponse
			}
			g.loaded.Farm.ServerTime = m.ServerTime
			g.loaded.Farm.NatureReady = m.NatureReady
			g.loaded.Farm.ModeCommandsBound = m.ModeCommandsBound
			return nil
		})
		if err != nil {
			fail(err)
			return
		}
		// A capability change is current metadata, not proof of a new mode.
		// Drop the previous opaque proof and obtain a fresh full on next idle.
		if old.ModeCommandsBound != g.loaded.Farm.ModeCommandsBound {
			proof = nil
		}
		g.farmView.proof = proof
		g.farmView.anchor = g.farmViewAnchor(scope, pose)
		return
	}
	full, ok := out.view.Full()
	if !ok || out.state == nil {
		fail(client.ErrResponse)
		return
	}
	if full.Revision < scope.RevisionFloor {
		g.clearMMOFarmView()
		return // normal higher-revision full reconcile
	}
	sameRevisionDrift := false
	proof, err := out.view.AcceptFull(q.api, g.auth, scope, func(f client.Farm) error {
		if f.FarmID != old.FarmID || f.SchemaVersion != old.SchemaVersion || f.ServerTime.Before(old.ServerTime) || f.LastSimulatedAt.Before(old.LastSimulatedAt) || out.state.InTown() || out.state.InInterior() {
			return client.ErrResponse
		}
		if f.Revision == old.Revision && f.LastSimulatedAt.Equal(old.LastSimulatedAt) && bytes.Equal(f.Snapshot, old.Snapshot) {
			// Even a full fallback must validate, but identical durable bytes
			// do not invalidate the renderer, selection or gameplay state.
			g.loaded.Farm.ServerTime = f.ServerTime
			g.loaded.Farm.NatureReady = f.NatureReady
			g.loaded.Farm.ModeCommandsBound = f.ModeCommandsBound
			return nil
		}
		sameRevisionDrift = f.Revision == old.Revision
		if !g.installMMOSnapshot(client.Loaded{Profile: q.profile, Farm: f}, out.state) {
			return client.ErrResponse
		}
		return nil
	})
	if err != nil {
		fail(err)
		return
	}
	if sameRevisionDrift {
		// Same-revision changed durable bytes can imply stale server-side
		// movement geometry; never unlock actions using the old lease.
		g.closeFarmMovement()
		g.openFarmMovement()
		return
	}
	if old.ModeCommandsBound != g.loaded.Farm.ModeCommandsBound {
		proof = nil
	}
	g.farmView.proof = proof
	g.farmView.anchor = g.farmViewAnchor(scope, pose)
	g.farmView.next = now.Add(mmoFarmViewInterval)
}
