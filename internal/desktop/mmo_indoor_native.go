//go:build !js

package desktop

import (
	"context"
	"fmt"
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Only the server grants a live room. The committed private farm in
// preview.s always remains outside, with Visit nil. A projection is temporary
// presentation, never a local game update or save.
type mmoIndoorRuntime struct {
	mode     string // entering, room, leaving, recover
	socket   *client.IndoorSocket
	neutral  bool
	floor    int64
	nextRead time.Time
	build    mmoIndoorBuild
}
type mmoIndoorResult struct {
	kind      string
	auth      client.Auth
	recovery  client.IndoorRecovery
	state     *r.State
	floor     int64
	err       error
	furniture *client.CommandOutcome
}

func (v *mmoIndoorResult) close() {
	if v == nil {
		return
	}
	if v.recovery.Indoor != nil {
		v.recovery.Indoor.Close()
	}
	if v.recovery.Farm != nil {
		v.recovery.Farm.Close()
	}
}
func (g *mmoShell) resetMMOIndoor() {
	if g.indoor.socket != nil {
		g.indoor.socket.SetDirection(protocol.DirectionStop)
		g.indoor.socket.Close()
	}
	g.indoor = mmoIndoorRuntime{}
}
func (g *mmoShell) recoverIndoorView() {
	if g.indoor.socket != nil {
		g.indoor.socket.Close()
		g.indoor.socket = nil
	}
	g.indoor.mode = "recover"
	g.indoor.build = mmoIndoorBuild{}
	g.indoor.neutral = true
	g.indoor.floor = max(g.indoor.floor, g.lastRevision, g.loaded.Farm.Revision, g.acknowledgedFloor[g.commandOwner()])
	g.closeFarmMovement()
}

func mmoIndoorProjection(s *r.State, pose protocol.IndoorPose) (*r.State, bool) {
	if s == nil || s.InTown() || s.InInterior() || s.Interior == nil ||
		s.Interior.HouseID != r.MainHouseInteriorID || s.Interior.RoomID != pose.RoomID ||
		pose.RoomID != r.MMOIndoorRoomID || pose.Generation == 0 || !s.NearInteriorEntrance() {
		return nil, false
	}
	at := world.Vec{X: pose.X, Y: pose.Y}
	if math.IsNaN(at.X) || math.IsNaN(at.Y) || math.IsInf(at.X, 0) || math.IsInf(at.Y, 0) {
		return nil, false
	}
	cp := *s
	room := *s.Interior
	room.Visit = &r.InteriorVisit{Position: at}
	cp.Interior = &room
	if !cp.InteriorFits(at) {
		return nil, false
	}
	return &cp, true
}
func (g *mmoShell) indoorProjection() (*r.State, protocol.IndoorPose, client.IndoorLease, bool) {
	i := &g.indoor
	if i.mode != "room" || i.socket == nil || g.preview == nil || g.preview.s == nil || !g.loaded.Farm.ModeCommandsBound ||
		g.loaded.Profile.Account != g.auth.Account || g.loaded.Profile.FarmID != g.auth.FarmID || g.loaded.Farm.FarmID != g.auth.FarmID ||
		g.loaded.Farm.Revision < max(i.floor, g.lastRevision, g.acknowledgedFloor[g.commandOwner()]) {
		return nil, protocol.IndoorPose{}, client.IndoorLease{}, false
	}
	p, ok := i.socket.LatestPose()
	l, live := i.socket.Lease()
	if !ok || !live || p.Generation != l.Generation || p.Revision != g.loaded.Farm.Revision || l.AccountID != g.auth.Account.ID || l.FarmID != g.auth.FarmID {
		return nil, p, l, false
	}
	s, ok := mmoIndoorProjection(g.preview.s, p)
	return s, p, l, ok
}
func (g *mmoShell) canEnterMMOIndoor() bool {
	if _, ok := g.api.(client.IndoorTransport); !ok || g.indoor.mode != "" || g.townBlocksFarm() || !g.loaded.Farm.ModeCommandsBound ||
		g.farmMap.phase != "" || g.townMarket.open || g.townMarket.read != nil || g.fishingLocked() || g.building.open || g.productive.open || g.townShop.open || g.shipping.open || g.journal.ui.open || g.journal.read != nil || g.preview == nil ||
		g.preview.s == nil || g.preview.fishingModal() || g.preview.fishing.selected {
		return false
	}
	view, ok := g.plainFarmView()
	if !ok {
		return false
	}
	return view.state.NearInteriorEntranceAt(view.position)
}
func indoorRecoveryResult(ctx context.Context, api client.IndoorTransport, a client.Auth, floor int64, kind string, enabled bool) *mmoIndoorResult {
	v := &mmoIndoorResult{kind: kind, auth: a, floor: floor}
	if prediction, ok := api.(client.IndoorFarmPredictionRecoveryAPI); enabled && ok {
		v.recovery, v.err = prediction.RecoverIndoorModeWithFarmPrediction(ctx, a)
	} else {
		v.recovery, v.err = api.RecoverIndoorMode(ctx, a)
	}
	if v.err == nil {
		v.state, v.err = decodeMMOFarm(v.recovery.Loaded.Farm)
	}
	if ctx.Err() != nil && v.err == nil {
		v.err = client.ErrTransport
	}
	if v.err != nil {
		v.close()
	}
	return v
}
func (g *mmoShell) beginMMOIndoorEnter() bool {
	if !g.canEnterMMOIndoor() {
		return false
	}
	a, api, s, rev, enabled := g.auth, g.api.(client.IndoorTransport), g.movement.socket, g.loaded.Farm.Revision, g.farmPredictionEnabled
	g.indoor = mmoIndoorRuntime{mode: "entering", neutral: true, floor: rev}
	s.SetDirection(protocol.DirectionStop)
	g.start(func(ctx context.Context) mmoResult {
		op, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		ack, err := api.EnterIndoor(op, a, s, rev)
		if err != nil {
			return mmoResult{indoor: &mmoIndoorResult{kind: "enter", auth: a, floor: rev, err: err}}
		}
		s.Close()
		return mmoResult{indoor: indoorRecoveryResult(op, api, a, ack.Revision, "enter", enabled)}
	})
	return true
}
func (g *mmoShell) beginMMOIndoorLeave() bool {
	api, ok := g.api.(client.IndoorTransport)
	if !ok || g.pending != nil || g.inputFocusBlocked || g.commands.retry != nil || g.indoor.build.panel.build {
		return false
	}
	s, p, l, ready := g.indoorProjection()
	if !ready || !s.NearInteriorExit() {
		return false
	}
	socket := g.indoor.socket
	stop, lease, stopped := socket.StoppedWitness()
	if !stopped || stop != p || lease != l {
		return false
	}
	a, enabled := g.auth, g.farmPredictionEnabled
	g.indoor.mode = "leaving"
	g.indoor.neutral = true
	g.start(func(ctx context.Context) mmoResult {
		op, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := api.LeaveIndoor(op, a, socket, p.Revision); err != nil {
			return mmoResult{indoor: &mmoIndoorResult{kind: "leave", auth: a, floor: p.Revision, err: err}}
		}
		socket.Close()
		return mmoResult{indoor: indoorRecoveryResult(op, api, a, p.Revision, "leave", enabled)}
	})
	return true
}
func (g *mmoShell) beginMMOIndoorRecovery() bool {
	api, ok := g.api.(client.IndoorTransport)
	_, unresolved := g.indoorUnresolved()
	if !ok || unresolved || g.pending != nil || g.auth.AccessToken == "" || g.indoor.mode != "recover" {
		return false
	}
	a, floor, enabled := g.auth, g.indoor.floor, g.farmPredictionEnabled
	g.start(func(ctx context.Context) mmoResult {
		op, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return mmoResult{indoor: indoorRecoveryResult(op, api, a, floor, "recover", enabled)}
	})
	return true
}
func (g *mmoShell) finishMMOIndoor(v *mmoIndoorResult) {
	if v == nil {
		return
	}
	if g.indoor.mode == "" || v.auth != g.auth {
		v.close()
		return
	}
	if v.furniture != nil {
		g.finishMMOIndoorFurniture(v)
		return
	}
	g.indoor.floor = max(g.indoor.floor, v.floor, g.lastRevision, g.acknowledgedFloor[g.commandOwner()])
	if g.acknowledgedFloor == nil {
		g.acknowledgedFloor = make(map[mmoCommandOwner]int64)
	}
	g.acknowledgedFloor[g.commandOwner()] = max(g.acknowledgedFloor[g.commandOwner()], v.floor)
	fail := func() {
		v.close()
		g.recoverIndoorView()
		g.notice = "Chưa xác minh được chế độ. Đang tự kiểm tra lại; Esc: menu."
	}
	if v.err != nil || v.state == nil {
		fail()
		return
	}
	loaded := v.recovery.Loaded
	if loaded.Profile.Account != g.auth.Account || loaded.Profile.FarmID != g.auth.FarmID || loaded.Farm.FarmID != g.auth.FarmID || !loaded.Farm.ModeCommandsBound ||
		loaded.Farm.Revision < g.indoor.floor || v.state.InTown() || v.state.InInterior() {
		fail()
		return
	}
	if v.kind == "read" {
		if g.indoor.mode != "room" || g.indoor.socket == nil {
			fail()
			return
		}
		p, live := g.indoor.socket.LatestPose()
		if !live || p.Revision != loaded.Farm.Revision {
			fail()
			return
		}
		if _, ok := mmoIndoorProjection(v.state, p); !ok {
			fail()
			return
		}
		if !g.installMMOSnapshot(loaded, v.state) {
			fail()
			return
		}
		g.indoor.neutral = true
		return
	}
	switch v.recovery.Mode {
	case client.IndoorRecoveryRoom:
		if v.recovery.Indoor == nil || v.recovery.Farm != nil {
			fail()
			return
		}
		p, ok := v.recovery.Indoor.LatestPose()
		l, live := v.recovery.Indoor.Lease()
		if !ok || !live || l.AccountID != g.auth.Account.ID || l.FarmID != g.auth.FarmID || p.Generation != l.Generation || p.Revision != loaded.Farm.Revision {
			fail()
			return
		}
		if _, ok = mmoIndoorProjection(v.state, p); !ok {
			fail()
			return
		}
		if !g.installMMOSnapshot(loaded, v.state) {
			fail()
			return
		}
		g.closeFarmMovement()
		if g.indoor.socket != nil {
			g.indoor.socket.Close()
		}
		g.indoor.socket = v.recovery.Indoor
		g.indoor.mode = "room"
		g.indoor.neutral = true
		g.notice = "Đã vào nhà. WASD để đi, E ở cửa để ra."
	case client.IndoorRecoveryFarm:
		if v.recovery.Farm == nil || v.recovery.Indoor != nil {
			fail()
			return
		}
		p, ok := v.recovery.Farm.LatestPose()
		l, live := v.recovery.Farm.CadenceLease()
		if !ok || !live || l.AccountID != g.auth.Account.ID || l.FarmID != g.auth.FarmID || p.Generation != l.Generation || p.Revision != loaded.Farm.Revision {
			fail()
			return
		}
		if !g.installMMOSnapshot(loaded, v.state) {
			fail()
			return
		}
		g.resetMMOIndoor()
		g.closeFarmMovement()
		g.finishFarmMovement(mmoResult{movement: v.recovery.Farm})
		g.farmNeutral = true
		g.notice = "Đã xác minh đang ở sân nông trại."
	default:
		fail()
	}
}
func indoorDirection() protocol.Direction {
	if d := townDirection(); d != protocol.DirectionStop {
		return d
	}
	in := riverControls()

	if math.Abs(in.dx) >= math.Abs(in.dy) && math.Abs(in.dx) > .2 {
		if in.dx < 0 {
			return protocol.DirectionLeft
		}
		return protocol.DirectionRight
	}
	if math.Abs(in.dy) > .2 {
		if in.dy < 0 {
			return protocol.DirectionUp
		}
		return protocol.DirectionDown
	}
	return protocol.DirectionStop
}

// Use vector input only for actual room movement. Keep the existing physical
// release/interaction helpers cardinal so opposing held keys cannot open gates.
func indoorMoveDirection() protocol.Direction {
	k := mmoSampleMovementKeys()
	if !k.neutral() {
		return k.direction()
	}
	in := riverControls()
	return (mmoMovementKeys{up: in.dy < -.2, down: in.dy > .2, left: in.dx < -.2, right: in.dx > .2}).direction()
}

// Physical neutral is only observed while focused, outside a modal/pending
// request. No synthetic Stop can release the transport's busy latch.
func (g *mmoShell) stepMMOIndoorMovement(d protocol.Direction, ready bool) {
	i := &g.indoor
	if i.socket == nil {
		return
	}
	p, live := i.socket.LatestPose()
	if !live {
		g.recoverIndoorView()
		g.notice = "Mất kết nối nhà. Đang tự xác minh lại."
		return
	}
	if !ready || p.Busy || d == protocol.DirectionStop && i.neutral {
		i.socket.SetDirection(protocol.DirectionStop)
		if ready && !p.Busy && d == protocol.DirectionStop && indoorDirection() == protocol.DirectionStop && i.socket.ConfirmPhysicalNeutral() {
			i.neutral = false
		} else if !ready || p.Busy {
			i.neutral = true
		}
		return
	}
	if i.neutral {
		i.socket.SetDirection(protocol.DirectionStop)
		return
	}
	if d == protocol.DirectionStop {
		i.socket.SetDirection(d)
		if indoorDirection() == protocol.DirectionStop {
			i.socket.ConfirmPhysicalNeutral()
		}
		return
	}
	i.socket.SetDirection(d)
}
func (g *mmoShell) advanceMMOIndoor(ready bool) bool {
	i := &g.indoor
	if i.mode == "" {
		if ready && (inpututil.IsKeyJustPressed(e.KeyE) || farmPadTap(e.StandardGamepadButtonRightLeft)) && indoorDirection() == protocol.DirectionStop && g.beginMMOIndoorEnter() {
			return true
		}
		return false
	}
	if i.mode == "room" && i.socket != nil {
		p, live := i.socket.LatestPose()
		if !live {
			g.recoverIndoorView()
			g.notice = "Mất kết nối nhà. Đang tự xác minh lại."
			return true
		}
		if g.pending == nil && p.Revision > g.loaded.Farm.Revision && time.Now().After(i.nextRead) {
			i.nextRead = time.Now().Add(time.Second)
			i.socket.SetDirection(protocol.DirectionStop)
			i.neutral = true
			a, api, floor := g.auth, g.api, p.Revision
			g.start(func(ctx context.Context) mmoResult {
				op, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()
				v := &mmoIndoorResult{kind: "read", auth: a, floor: floor}
				me, err := api.Me(op, a.AccessToken)
				if err != nil || me.Account != a.Account || me.FarmID != a.FarmID {
					if err == nil {
						err = client.ErrIdentity
					}
					v.err = err
					return mmoResult{indoor: v}
				}
				f, err := api.Farm(op, a.AccessToken)
				v.err = err
				if err == nil {
					v.recovery.Loaded = client.Loaded{Profile: me, Farm: f}
					v.state, v.err = decodeMMOFarm(f)
				}
				return mmoResult{indoor: v}
			})
			return true
		}
		scene, _, _, valid := g.indoorProjection()
		if valid {
			// A build panel owns input and never sends room movement.
			if g.updateMMOIndoorBuild(scene, ready && g.pending == nil) {
				g.stepMMOIndoorMovement(protocol.DirectionStop, false)
				return true
			}
		} else {
			i.build.review = nil
			i.build.accept = false
		}
		g.stepMMOIndoorMovement(indoorMoveDirection(), ready && g.pending == nil && valid)
		if ready && g.pending == nil && valid && indoorDirection() == protocol.DirectionStop && (inpututil.IsKeyJustPressed(e.KeyE) || farmPadTap(e.StandardGamepadButtonRightLeft)) {
			g.beginMMOIndoorLeave()
		}
	}
	if ready && g.pending == nil {
		if inpututil.IsKeyJustPressed(e.KeyEscape) {
			g.openMMOSystemMenu(false)
		}
	}
	return true
}
func (g *mmoShell) drawMMOIndoor(dst *e.Image) bool {
	if g.indoor.mode == "" {
		return false
	}
	dst.Fill(dark)
	s, p, _, ok := g.indoorProjection()
	if !ok {
		g.ui.center(dst, 640, 230, "Đang xác minh chế độ nhà online", 31, cream)
		g.ui.fitLabel(dst, 180, 295, 920, g.notice, 20, mint)
		if g.indoor.mode == "recover" {
			g.ui.center(dst, 640, 350, "Đang tự kiểm tra · Esc: menu", 20, cream)
		}
		return true
	}
	// Borrow the real renderer on the Update/Draw thread, without copying
	// its locks/atomics. Restore every presentation field and the exact
	// canonical pointer before returning. No offline update or save.
	render := g.preview
	oldState, oldPanel, oldHelp := render.s, render.interiorUI, render.help
	oldWalk, oldFrame, oldIdle, oldStride, oldDir := render.walk, render.frame, render.idle, render.stride, render.dir
	defer func() {
		render.s, render.interiorUI, render.help = oldState, oldPanel, oldHelp
		render.walk, render.frame, render.idle, render.stride, render.dir = oldWalk, oldFrame, oldIdle, oldStride, oldDir
	}()
	render.s = s
	render.interiorUI = g.indoor.build.panel
	render.help = false
	render.walk = p.Moving
	render.frame = g.frame
	render.idle = float64(g.frame%120) / 60
	// Cosmetic frame phase only; server movement/feet remain unpredicted.
	if render.walk {
		render.stride = float64(g.frame%36) * 63 / 36
	}
	switch p.Facing {
	case protocol.DirectionUp:
		render.dir = r.At(-1, 0)
	case protocol.DirectionDown:
		render.dir = r.At(1, 0)
	case protocol.DirectionLeft:
		render.dir = r.At(0, -1)
	case protocol.DirectionRight:
		render.dir = r.At(0, 1)
	}
	render.drawInteriorFrame(dst)
	// Reuse native build art and layout but replace the offline save control.
	if g.indoor.build.panel.build {
		b := interiorActionBoxes[interiorSaveButton]
		fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), farmCream)
		g.ui.fitLabel(dst, 700, 655, 518, g.notice, 18, cream)
		g.drawIndoorReview(dst)
		return true
	}
	// Replace offline action panel and save controls with real online state.
	bevel(dst, 680, 100, 558, 560, farmCream)
	g.ui.label(dst, 700, 120, "Nhà riêng online", 28, bark)
	g.ui.fitLabel(dst, 700, 181, 518, fmt.Sprintf("Tiến trình server · revision %d", p.Revision), 18, farmMuted)
	g.ui.fitLabel(dst, 700, 218, 518, "WASD / cần trái: di chuyển", 18, farmMuted)
	g.ui.fitLabel(dst, 700, 250, 518, "E ở cửa: trở về sân nông trại", 18, farmMuted)
	g.ui.fitLabel(dst, 700, 282, 518, "F1: trợ giúp · Esc: menu", 18, farmMuted)
	g.button(dst, interiorActionBoxes[interiorBuildButton], "Trang trí · B", false)
	g.ui.fitLabel(dst, 700, 350, 518, g.notice, 18, farmGreen)
	return true
}
