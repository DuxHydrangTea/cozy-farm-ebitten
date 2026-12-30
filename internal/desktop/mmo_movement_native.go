//go:build !js

package desktop

import (
	"context"
	"math"
	"os"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

type mmoMovementUI struct {
	enabled, opening, reading bool
	revisionRebind            bool // explicit local experimental flag; never authority
	socket                    *client.FarmSocket
	actions                   client.CadenceTransport
	pose                      client.FarmPose
	hasPose                   bool
	from, to, lastVisual      world.Vec
	at, nextRead              time.Time
	prediction                mmoFarmPrediction                // private visual only; never movement/action authority
	predictionConsumed        client.FarmPredictionObservation // exact accepted pose pair, visual gate only
	presentation              *mmoFarmPresentation
	display                   mmoFarmDisplayHandoff // actual scene handoff, survives prediction retirement only until next validated draw
	camera                    mmoFarmCameraRuntime
}

func (g *mmoShell) closeFarmMovement() {
	g.closeMMOFarmMap()
	g.clearMMOFarmView()
	if t := g.cadenceTracker(); t != nil {
		t.Disconnect()
	}
	if g.movement.socket != nil {
		g.movement.socket.Close()
	}
	enabled, rebind := g.movement.enabled, g.movement.revisionRebind
	g.movement = mmoMovementUI{enabled: enabled, revisionRebind: rebind}
}

// configureMMOMovementRollout is called once by the desktop entry point,
// before authentication or any socket opens. Keep zero-value shells legacy
// for diagnostics and tests. The kill switch is local configuration only;
// it is never a server/command capability or a persisted preference.
func (g *mmoShell) configureMMOMovementRollout() {
	legacy := os.Getenv("COZY_MMO_MOVEMENT_V1") == "1"
	_, farm := g.api.(client.FarmPredictionAPI)
	_, town := g.api.(client.TownPredictionAPI)
	_, townBase := g.api.(client.TownAPI)
	g.farmPredictionEnabled = !legacy && g.movement.enabled && farm
	g.movement.revisionRebind = g.farmPredictionEnabled && os.Getenv("COZY_MMO_REBIND_REVISION") == "1"
	g.townPredictionEnabled = !legacy && townBase && town
}

// Capability negotiation is a per-connection rollout choice. A failed V2
// dial is not retried on V1; old adapters without the capability stay legacy.
func dialMMOFarmMovement(ctx context.Context, api client.FarmMovementAPI, a client.Auth, enabled bool) (*client.FarmSocket, error) {
	if prediction, ok := api.(client.FarmPredictionAPI); enabled && ok {
		return prediction.OpenFarmPredictionSocket(ctx, a)
	}
	return api.OpenFarmSocket(ctx, a)
}

func (g *mmoShell) openFarmMovement() {
	api, ok := g.api.(client.FarmMovementAPI)
	if g.indoor.mode != "" || g.townBlocksFarm() || !g.movement.enabled || !ok || g.pending != nil || g.auth.AccessToken == "" || g.preview == nil || g.preview.s.InTown() || g.preview.s.InInterior() || g.movement.socket != nil {
		return
	}
	a, enabled := g.auth, g.farmPredictionEnabled
	g.movement.opening = true
	g.commands.busy = true
	g.start(func(ctx context.Context) mmoResult {
		socket, err := dialMMOFarmMovement(ctx, api, a, enabled)
		if ctx.Err() != nil && socket != nil {
			socket.Close()
			socket = nil
			err = client.ErrTransport
		}
		return mmoResult{movementOpen: true, movement: socket, err: err}
	})
}
func (g *mmoShell) finishFarmMovement(result mmoResult) {
	g.movement.opening = false
	g.commands.busy = false
	if result.err != nil || result.movement == nil {
		g.notice = "Chưa kết nối được di chuyển. Đang tự xác minh lại."
		return
	}
	socket := result.movement
	lease, ok := socket.CadenceLease()
	if !ok || lease.AccountID != g.auth.Account.ID || lease.FarmID != g.auth.FarmID {
		socket.Close()
		g.notice = "Kết nối farm không khớp."
		return
	}
	g.movement.prediction.retire(time.Now())
	g.movement.socket = socket
	if binder, ok := g.api.(client.FarmActionBinder); ok {
		g.movement.actions, _ = binder.BindFarmActions(socket, g.auth)
	}
	g.movement.hasPose = false
	g.pollFarmMovementPose()
	g.notice = "Di chuyển bằng WASD hoặc phím mũi tên."
}
func (g *mmoShell) farmMovementReady() bool {
	if !g.movement.enabled {
		return true
	}
	if g.movement.socket == nil || !g.movement.hasPose || g.preview == nil {
		return false
	}
	l, ok := g.movement.socket.CadenceLease()
	return ok && l.AccountID == g.auth.Account.ID && l.FarmID == g.auth.FarmID && g.movement.pose.Generation == l.Generation && g.movement.pose.Revision == g.loaded.Farm.Revision
}
func (g *mmoShell) acceptFarmPose(p client.FarmPose) {
	m := &g.movement
	if m.hasPose && p == m.pose {
		return
	}
	// Other paths that accept a public pose must not retain a private
	// proof of a different pose. The paired polling path installs it below.
	m.predictionConsumed = client.FarmPredictionObservation{}
	now := time.Now()
	pos := world.Vec{X: p.X, Y: p.Y}
	if !m.hasPose || p.Generation != m.pose.Generation {
		m.from, m.to, m.lastVisual = pos, pos, pos
	} else {
		m.from = m.visualAt(now)
		m.to = pos
		// Large corrections/handoff snap; never interpolate through a
		// teleport or predict beyond the latest server-confirmed feet.
		if world.Dist2(m.from, pos) > 32*32 {
			m.from = pos
			m.camera.resetPending = true
		}
	}
	m.pose = p
	m.hasPose = true
	m.at = now
}

// The negotiated accessor returns the same independently accepted public pose
// and its private envelope atomically. Retain only this exact receipt for the
// visual race gate; the public pose and old command witnesses stay authoritative.
// Legacy or faulted prediction keeps the original LatestPose path.
func (g *mmoShell) pollFarmMovementPose() (client.FarmPose, bool) {
	m := &g.movement
	if g.farmPredictionEnabled {
		if raw, ok := m.socket.LatestFarmPrediction(); ok {
			g.acceptFarmPose(raw.Pose)
			// No local writer history is needed for the consumed-pair proof.
			raw.Inputs = client.MovementInputHistory{}
			m.predictionConsumed = raw
			return raw.Pose, true
		}
	}
	m.predictionConsumed = client.FarmPredictionObservation{}
	pose, ok := m.socket.LatestPose()
	if ok {
		g.acceptFarmPose(pose)
	}
	return pose, ok
}
func (m *mmoMovementUI) visualAt(now time.Time) world.Vec {
	t := math.Max(0, math.Min(1, float64(now.Sub(m.at))/float64(100*time.Millisecond)))
	return world.Vec{X: m.from.X + (m.to.X-m.from.X)*t, Y: m.from.Y + (m.to.Y-m.from.Y)*t}
}
func mmoMovementInputDown() bool {
	return e.IsKeyPressed(e.KeyW) || e.IsKeyPressed(e.KeyS) ||
		e.IsKeyPressed(e.KeyA) || e.IsKeyPressed(e.KeyD) ||
		e.IsKeyPressed(e.KeyArrowUp) || e.IsKeyPressed(e.KeyArrowDown) ||
		e.IsKeyPressed(e.KeyArrowLeft) || e.IsKeyPressed(e.KeyArrowRight)
}

// Modal dismissal is not a movement edge. Only a real physically neutral
// frame releases this latch; a synthetic requested Stop is insufficient.
// Keep the legacy no-socket diagnostic behavior unchanged.
func (g *mmoShell) farmModalClosed(wasOpen bool) {
	if !wasOpen || !g.movement.enabled || g.auth.AccessToken == "" {
		return
	}
	g.farmNeutral = true
	g.movement.prediction.interrupt(time.Now())
	if g.movement.socket != nil {
		g.movement.socket.SetDirection(protocol.DirectionStop)
	}
}

func (g *mmoShell) farmInputDirection() protocol.Direction {
	if g.farmMap.phase != "" {
		return protocol.DirectionStop
	}
	if g.farmNeutral {
		if e.IsFocused() && !g.inputFocusBlocked && indoorDirection() == protocol.DirectionStop {
			g.farmNeutral = false
		}
		return protocol.DirectionStop
	}
	if g.indoor.mode != "" || g.fishingLocked() {
		return protocol.DirectionStop
	}
	if g.inputFocusBlocked || g.building.review != nil || g.productive.open || g.shipping.open || g.cadencePending() || g.cadenceVisualActive() || g.commands.busy || g.preview == nil || g.preview.s.InTown() || g.preview.s.InInterior() || !e.IsFocused() {

		return protocol.DirectionStop
	}
	switch {
	case e.IsKeyPressed(e.KeyW) || e.IsKeyPressed(e.KeyArrowUp):
		return protocol.DirectionUp
	case e.IsKeyPressed(e.KeyS) || e.IsKeyPressed(e.KeyArrowDown):
		return protocol.DirectionDown
	case e.IsKeyPressed(e.KeyA) || e.IsKeyPressed(e.KeyArrowLeft):
		return protocol.DirectionLeft
	case e.IsKeyPressed(e.KeyD) || e.IsKeyPressed(e.KeyArrowRight):
		return protocol.DirectionRight
	}
	return protocol.DirectionStop
}
func (g *mmoShell) advanceFarmMovement() {
	m := &g.movement
	if !m.enabled || m.socket == nil {
		return
	}
	pose, ok := g.pollFarmMovementPose()
	if !ok {
		m.prediction.retire(time.Now())
		g.clearMMOFarmView()
		m.socket.Close()
		m.socket = nil
		m.actions = nil
		// Freeze the last confirmed presentation feet, not the older
		// checkpoint in the durable snapshot. No motion is predicted
		// after disconnect and every mutation remains locked.
		if m.hasPose {
			m.from = m.to
			m.lastVisual = m.to
			m.pose.Moving = false
			m.at = time.Now()
		}
		g.notice = "Mất kết nối di chuyển. Đang tự xác minh lại."
		return
	}
	// Capture the visual gate before farmInputDirection can clear its
	// neutral latch. The original input function is still called exactly
	// once, and only its direction is sent to the existing writer.
	focused := e.IsFocused()
	allowed := g.farmPredictionAllowed(focused)
	actual := g.farmInputDirection()
	physicalNeutral := allowed && focused && !mmoMovementInputDown() && actual == protocol.DirectionStop
	g.writeFarmDirection(actual, allowed, physicalNeutral, time.Now(), g.farmPredictionRevisionWaitAllowed(focused))
	g.maybeReadFarmMovementRevision(pose, time.Now())
}

func (g *mmoShell) maybeReadFarmMovementRevision(pose client.FarmPose, now time.Time) {
	m := &g.movement
	// Movement checkpoints can advance durable revision independently of
	// tools. Refresh only when observed revision is ahead, coalesced; no
	// network or database request on every frame. If a foreground gesture
	// just canceled an idle read, dispatch it this frame; exact movement
	// revision gates still deny stale mutations, and refresh next frame.
	if g.pending == nil && !g.farmViewPreemptedThisFrame() && !g.cadencePending() && g.commands.retry == nil && g.preview != nil && pose.Revision > g.loaded.Farm.Revision && !m.nextRead.After(now) {
		m.nextRead = now.Add(time.Second)
		m.reading = true
		a, api, prior := g.auth, g.api, g.loaded
		g.start(func(ctx context.Context) mmoResult {
			result := loadMMOAfterVerifiedProfile(ctx, api, a, prior)
			result.movementRead = true
			return result
		})
	}
}

// One render-owned scratch per movement session. State contains a large
// inline tile grid; allocating a second State for each Draw or camera hit
// test produces substantial GC pressure. The borrowed State is only a
// shallow presentation copy, never an authoritative or writable snapshot.
type mmoFarmPresentation struct {
	state r.State
	busy  bool
}

// withPresentation is synchronous on the Ebitengine UI thread. Borrowed
// state must not leave the callback or be used for gameplay mutations.
// Reentrant callers get independent scratch and the original pointer (even
// another presentation) is restored on return or panic.
func (m *mmoMovementUI) withPresentation(p *riverGame, pose world.Vec, draw func()) {
	if m.presentation == nil {
		m.presentation = new(mmoFarmPresentation)
	}
	scratch := m.presentation
	if scratch.busy {
		scratch = new(mmoFarmPresentation)
	}
	original := p.s
	scratch.busy = true
	scratch.state = *original
	scratch.state.Player = pose
	p.s = &scratch.state
	// The borrowed view changes only Player; pen geometry is identical.
	// Lend the cache identity to this scratch only if it belonged to the
	// exact original (or to its enclosing borrow). penPathPlans still
	// checks the opaque layout revision before serving any cached plans.
	if p.penPathCache.owner == original {
		p.penPathCache.owner = &scratch.state
	}
	defer func() {
		p.s = original
		if p.penPathCache.owner == &scratch.state {
			// Keep the map on the original identity only when its revision
			// matches. Lazy layout/session changes limited to a scratch must
			// not be cached on the original. Nested calls restore in reverse
			// order; an explicitly cleared/replaced cache is never resurrected.
			if p.penPathCache.revision == original.PenVisualRevision() {
				p.penPathCache.owner = original
			} else {
				p.penPathCache = riverPenPathCache{}
			}
		}
		// Do not retain authoritative snapshot references between borrows
		// or after the movement session is replaced during a callback.
		scratch.state = r.State{}
		scratch.busy = false
	}()
	draw()
}

func (g *mmoShell) withFarmProjection(position world.Vec, draw func()) {
	p := g.preview
	m := &g.movement
	if p == nil || !m.enabled || !m.hasPose || p.s.InTown() || p.s.InInterior() {
		draw()
		return
	}
	m.withPresentation(p, position, draw)
}

func (g *mmoShell) withFarmPose(draw func()) {
	m := &g.movement
	// The waypoint HUD following a predicted scene must use the exact feet
	// drawn on this frame, not a second advancing interpolation sample.
	if (m.prediction.rendered || m.display.checkpointActive()) && m.prediction.renderedFrame == g.frame {
		g.withFarmProjection(m.lastVisual, draw)
		return
	}
	visual, _ := g.farmRenderVisual(time.Now())
	g.withFarmProjection(visual.Position, draw)
}
func (g *mmoShell) mmoCamera() riverCamera {
	if cam, ok := g.farmCameraDrawn(); ok {
		return cam
	}
	p, m := g.preview, &g.movement
	if !m.enabled || !m.hasPose {
		return p.cameraPixels()
	}
	// Mouse target mapping uses the last actually drawn camera, including
	// predicted presentation. This is NOT a reach, action, portal or stop
	// witness; those still use the existing confirmed transport pose.
	var cam riverCamera
	m.withPresentation(p, m.lastVisual, func() { cam = p.cameraPixels() })
	return cam
}
func (g *mmoShell) drawMMOFarmScene(screen *e.Image) {
	p, m := g.preview, &g.movement
	now := time.Now()
	focused := e.IsFocused()
	previousPrivate, previousCheckpoint := m.prediction.rendered, m.display.checkpointActive()
	visual, predicted := g.farmSceneVisual(now, focused)
	pos := visual.Position
	if !m.enabled || !m.hasPose {
		pos = p.s.Player
	}
	status := m.prediction.core.Status()
	hard := previousPrivate && !predicted && !m.display.checkpointActive() &&
		(status.NeedsNeutral || status.NeedsFresh || !focused || g.inputFocusBlocked)
	// A checkpoint's normal bounded settlement must keep the camera
	// filtering. Only an abrupt exit beyond its permitted step reanchors.
	hard = hard || (previousCheckpoint && !m.display.checkpointActive() &&
		world.Dist2(pos, m.lastVisual) > prediction.StepPixels*prediction.StepPixels+1e-6)
	cam := g.presentMMOFarmCamera(pos, now, focused, hard)
	g.withFarmProjection(visual.Position, func() {
		if m.enabled && m.hasPose {
			dist := math.Sqrt(world.Dist2(visual.Position, m.lastVisual))
			m.lastVisual = visual.Position
			previousPredicted := m.prediction.rendered
			m.prediction.rendered, m.prediction.renderedFrame = predicted, g.frame
			if predicted {
				// The private facing/motion/stride are renderer-local. Never
				// leave a predicted direction on the actual preview object.
				oldDir, oldWalk, oldStride := p.dir, p.walk, p.stride
				defer func() { p.dir, p.walk, p.stride = oldDir, oldWalk, oldStride }()
				if !previousPredicted {
					m.prediction.stride = oldStride
				}
				if visual.Moving {
					m.prediction.stride = math.Mod(m.prediction.stride+dist, 63)
				} else {
					m.prediction.stride = 0
				}
				p.walk, p.stride = visual.Moving, m.prediction.stride
			} else {
				// Keep legacy interpolation/presentation. A snap back from
				// a stopped predicted leg is not an authoritative walk.
				p.walk = m.pose.Moving || (!previousPredicted && dist > 0.01)
				if p.walk {
					p.stride = math.Mod(p.stride+dist, 63)
				} else {
					p.stride = 0
				}
			}
			switch visual.Facing {
			case protocol.DirectionUp:
				p.dir = r.At(-1, 0)
			case protocol.DirectionDown:
				p.dir = r.At(1, 0)
			case protocol.DirectionLeft:
				p.dir = r.At(0, -1)
			case protocol.DirectionRight:
				p.dir = r.At(0, 1)
			}
		}
		if swing, ok := g.cadence.visual.pose(now); ok {
			oldSwing, oldOnly, oldDir := p.swing, p.mmoPoseOnly, p.dir
			p.swing, p.mmoPoseOnly, p.dir = swing, true, g.cadence.visual.dir
			defer func() { p.swing, p.mmoPoseOnly, p.dir = oldSwing, oldOnly, oldDir }()
		}
		g.withCadenceFeel(now, func() { p.drawFarmScene(screen, cam, 640, 360, 2, false) })
	})
}
