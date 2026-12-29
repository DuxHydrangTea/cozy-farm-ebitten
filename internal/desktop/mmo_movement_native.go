//go:build !js

package desktop

import (
	"context"
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

type mmoMovementUI struct {
	enabled, opening, reading bool
	socket                    *client.FarmSocket
	actions                   client.CadenceTransport
	pose                      client.FarmPose
	hasPose                   bool
	from, to, lastVisual      world.Vec
	at, nextRead              time.Time
	presentation              *mmoFarmPresentation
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
	enabled := g.movement.enabled
	g.movement = mmoMovementUI{enabled: enabled}
}
func (g *mmoShell) openFarmMovement() {
	api, ok := g.api.(client.FarmMovementAPI)
	if g.indoor.mode != "" || g.townBlocksFarm() || !g.movement.enabled || !ok || g.pending != nil || g.auth.AccessToken == "" || g.preview == nil || g.preview.s.InTown() || g.preview.s.InInterior() || g.movement.socket != nil {
		return
	}
	a := g.auth
	g.movement.opening = true
	g.commands.busy = true
	g.start(func(ctx context.Context) mmoResult {
		socket, err := api.OpenFarmSocket(ctx, a)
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
	g.movement.socket = socket
	if binder, ok := g.api.(client.FarmActionBinder); ok {
		g.movement.actions, _ = binder.BindFarmActions(socket, g.auth)
	}
	g.movement.hasPose = false
	if pose, ok := socket.LatestPose(); ok {
		g.acceptFarmPose(pose)
	}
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
		}
	}
	m.pose = p
	m.hasPose = true
	m.at = now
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
	pose, ok := m.socket.LatestPose()
	if !ok {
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
	g.acceptFarmPose(pose)
	m.socket.SetDirection(g.farmInputDirection())
	// Movement checkpoints can advance durable revision independently of
	// tools. Refresh only when observed revision is ahead, coalesced; no
	// network or database request on every frame. If a foreground gesture
	// just canceled an idle read, dispatch it this frame; exact movement
	// revision gates still deny stale mutations, and refresh next frame.
	if g.pending == nil && !g.farmViewPreemptedThisFrame() && !g.cadencePending() && g.commands.retry == nil && g.preview != nil && pose.Revision > g.loaded.Farm.Revision && !m.nextRead.After(time.Now()) {
		m.nextRead = time.Now().Add(time.Second)
		m.reading = true
		a, api := g.auth, g.api
		g.start(func(ctx context.Context) mmoResult {
			result := loadMMO(ctx, api, a)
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
	defer func() {
		p.s = original
		// The pen visual cache is keyed by State pointer. A render copy
		// previously got a distinct pointer on every borrow; retaining
		// this key would allow stale geometry on a subsequent snapshot.
		if p.penPathCache.owner == &scratch.state {
			p.penPathCache = riverPenPathCache{}
		}
		// Do not retain authoritative snapshot references between borrows
		// or after the movement session is replaced during a callback.
		scratch.state = r.State{}
		scratch.busy = false
	}()
	draw()
}

func (g *mmoShell) withFarmPose(draw func()) {
	p := g.preview
	m := &g.movement
	if p == nil || !m.enabled || !m.hasPose || p.s.InTown() || p.s.InInterior() {
		draw()
		return
	}
	m.withPresentation(p, m.visualAt(time.Now()), draw)
}
func (g *mmoShell) mmoCamera() riverCamera {
	p, m := g.preview, &g.movement
	if !m.enabled || !m.hasPose {
		return p.cameraPixels()
	}
	// Input uses the feet drawn in the last frame, not a different
	// interpolated camera that the player hasn't seen yet.
	var cam riverCamera
	m.withPresentation(p, m.lastVisual, func() { cam = p.cameraPixels() })
	return cam
}
func (g *mmoShell) drawMMOFarmScene(screen *e.Image) {
	p, m := g.preview, &g.movement
	g.withFarmPose(func() {
		if m.enabled && m.hasPose {
			visual := p.s.Player
			dist := math.Sqrt(world.Dist2(visual, m.lastVisual))
			m.lastVisual = visual
			p.walk = m.pose.Moving || dist > 0.01
			if p.walk {
				p.stride = math.Mod(p.stride+dist, 63)
			} else {
				p.stride = 0
			}
			switch m.pose.Facing {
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
		if swing, ok := g.cadence.visual.pose(time.Now()); ok {
			oldSwing, oldOnly, oldDir := p.swing, p.mmoPoseOnly, p.dir
			p.swing, p.mmoPoseOnly, p.dir = swing, true, g.cadence.visual.dir
			defer func() { p.swing, p.mmoPoseOnly, p.dir = oldSwing, oldOnly, oldDir }()
		}
		p.drawFarmScene(screen, p.cameraPixels(), 640, 360, 2, false)
	})
}
