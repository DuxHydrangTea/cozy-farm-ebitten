//go:build !js

package desktop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Native fishing owns only transient input, handles and immutable intent.
// The durable read model is always the separately authenticated farm GET.
type mmoFishingScope struct {
	owner   mmoCommandOwner
	account client.Auth
	lease   client.FishingLease
	farm    *client.FarmSocket
	town    *client.TownConnection
	x, y    float64
	facing  protocol.Direction
}
type mmoFishingIntent struct {
	action *protocol.FishingActionRequest
	start  *protocol.FishingStartRequest
}
type mmoFishingRuntime struct {
	open            bool
	scope           mmoFishingScope
	mode            string
	message         string
	confirm         string
	confirmState    *r.State
	confirmRevision int64
	confirmCast     uint64
	neutral         bool
	held, sentDown  bool
	pressQueued     time.Time
	mouseArmed      bool
	nextSeq         uint64
	nextStatus      time.Time
	startRevision   int64
	handle          *protocol.FishingHandleRequest
	view            *protocol.FishingView
	closeRequested  bool
	cancelFresh     *atomic.Bool
}
type mmoFishingResult struct {
	kind     string
	owner    mmoCommandOwner
	original client.Auth
	scope    mmoFishingScope
	receipt  *client.FishingReceipt
	handle   *protocol.FishingHandleRequest
	status   client.FishingStatusResult
	down     bool
	accepted bool
	err      error
	noPost   bool
	replay   bool
	read     bool
	auth     client.Auth
	loaded   client.Loaded
	state    *r.State
	readErr  error
}

func mmoFishingFacing(d protocol.Direction) r.FishingFacing {
	switch d {
	case protocol.DirectionUp:
		return r.FishNorth
	case protocol.DirectionRight:
		return r.FishEast
	case protocol.DirectionDown:
		return r.FishSouth
	case protocol.DirectionLeft:
		return r.FishWest
	}
	return 0
}
func (g *mmoShell) fishingScopeFresh() (mmoFishingScope, *r.State, bool) {
	a := g.auth
	q := mmoFishingScope{owner: g.commandOwner(), account: a}
	if g.preview == nil || g.preview.s == nil || !g.loaded.Farm.ModeCommandsBound || g.loaded.Profile.Account != a.Account || g.loaded.Profile.FarmID != a.FarmID || g.loaded.Farm.FarmID != a.FarmID || g.loaded.Farm.Revision != g.lastRevision || g.loaded.Farm.Revision < g.acknowledgedFloor[q.owner] {
		return q, nil, false
	}
	if g.town.mode == "town" {
		cp, ok := g.townCommandProjection()
		if !ok {
			return q, nil, false
		}
		lease, ok := g.town.conn.FishingModeLease()
		if !ok {
			return q, nil, false
		}
		f := g.town.frame.Self
		q.lease = lease
		q.town = g.town.conn
		q.x = f.X
		q.y = f.Y
		q.facing = f.Facing
		return q, cp, true
	}
	v, ok := g.plainFarmView()
	if !ok {
		return q, nil, false
	}
	q.farm = g.movement.socket
	q.lease.FarmGeneration = v.lease.Generation
	q.x = v.position.X
	q.y = v.position.Y
	q.facing = v.facing
	cp := *v.state
	cp.Player = v.position
	return q, &cp, true
}
func (g *mmoShell) fishingLive(q mmoFishingScope) bool {
	if g.commandOwner() != q.owner || g.auth != q.account || g.preview == nil || !g.loaded.Farm.ModeCommandsBound {
		return false
	}
	if q.farm != nil {
		if g.town.mode != "" || g.movement.socket != q.farm {
			return false
		}
		p, ok := q.farm.LatestPose()
		l, live := q.farm.CadenceLease()
		return ok && live && l.AccountID == q.owner.account && l.FarmID == q.owner.farm && l.Generation == q.lease.FarmGeneration && !p.Moving && p.Generation == l.Generation && p.X == q.x && p.Y == q.y && p.Facing == q.facing
	}
	if q.town == nil || g.town.mode != "town" || g.town.conn != q.town || !g.town.hasFrame || !freshTownFrame(time.Now(), g.town.frame) || !g.town.pump.stopped() {
		return false
	}
	l, ok := q.town.FishingModeLease()
	p := g.town.frame.Self
	return ok && l == q.lease && g.town.frame.Generation == q.town.Generation() && p.PublicActorID == g.town.joined.PublicActorID && p.Motion == protocol.MotionIdle && p.X == q.x && p.Y == q.y && p.Facing == q.facing
}
func (g *mmoShell) fishingStop() {
	if g.movement.socket != nil {
		g.movement.socket.SetDirection(protocol.DirectionStop)
	}
	if g.town.pump != nil {
		g.town.pump.set(protocol.DirectionStop)
	}
}
func (g *mmoShell) fishingLocked() bool {
	_, pending := g.fishingRecovery[g.commandOwner()]
	return g.fishing.open || pending
}
func (g *mmoShell) fishCanOpen() bool {
	if g.helpBlocksInput() || g.farmMap.phase != "" || g.pending != nil || g.commands.busy || g.commands.retry != nil || g.cadencePending() || g.cadenceVisualActive() || g.refillAnomalyLocked() || g.townMarket.open || g.townMarket.read != nil || g.indoor.mode != "" || g.productive.open || g.shipping.open || g.building.open || g.journal.ui.open || g.townShop.open || g.inputFocusBlocked || mmoMovementInputDown() || townDirection() != protocol.DirectionStop {
		return false
	}
	if g.town.panel != nil && g.town.panel.open {
		return false
	}
	if _, ok := g.unresolved[g.commandOwner()]; ok {
		return false
	}
	_, ok := g.api.(client.FishingAPI)
	return ok
}
func (g *mmoShell) fishOpen() bool {
	if !g.fishCanOpen() {
		return false
	}
	q, cp, ok := g.fishingScopeFresh()
	if !ok {
		return false
	}
	view, rod, err := g.preview.s.FishingStatus()
	if err != nil {
		return false
	}
	_, spot := cp.FishingSpotAt(mmoFishingFacing(q.facing))
	if view.Pending == nil && !spot {
		return false
	}
	intro := !rod && q.town != nil && cp.FishingCanIntroduce(r.FishingInput{Facing: mmoFishingFacing(q.facing)})
	if !rod && !intro {
		return false
	}
	g.fishing = mmoFishingRuntime{open: true, scope: q, mode: "standard", message: "Space: thả câu · J: đổi độ khó · Esc: đóng"}
	if intro {
		g.fishing.confirm = "introduce"
		g.fishing.confirmState = g.preview.s
		g.fishing.confirmRevision = g.loaded.Farm.Revision
		g.fishing.message = "Nhận cần câu miễn phí? Enter xác nhận · Esc hủy"
	}
	g.fishingStop()
	g.clearMMOFarmView()
	return true
}
func fishingTerminal(err error) bool {
	var h *client.Error
	if !errors.As(err, &h) {
		return false
	}
	switch protocol.ErrorCode(h.Code) {
	case protocol.CodeForbidden:
		return h.Status == http.StatusForbidden
	case protocol.CodeStaleRevision, protocol.CodeRequestConflict, protocol.CodeBagFull:
		return h.Status == http.StatusConflict
	case protocol.CodeInvalidAction, protocol.CodeInvalidRequest, protocol.CodeInvalidJSON:
		return h.Status == http.StatusBadRequest
	}
	return false
}
func fishingPreflight(ctx context.Context, api client.API, a client.Auth, q mmoFishingScope, revision int64, replay bool) error {
	me, err := api.Me(ctx, a.AccessToken)
	if err != nil {
		return err
	}
	if me.Account != a.Account || me.FarmID != a.FarmID {
		return client.ErrIdentity
	}
	f, err := api.Farm(ctx, a.AccessToken)
	if err != nil {
		return err
	}
	if f.FarmID != a.FarmID || !f.ModeCommandsBound {
		return client.ErrModeNotReady
	}
	if replay {
		return nil
	}
	if f.Revision != revision {
		return client.ErrModeNotReady
	}
	if q.farm != nil {
		// A full GET can overlap a routine stop acknowledgement. Wait only
		// for the original exact pose, account, revision and lease to thaw;
		// no new movement or replacement connection can authorize this intent.
		deadline := time.NewTimer(350 * time.Millisecond)
		defer deadline.Stop()
		for {
			p, l, ok := q.farm.StoppedWitness()
			if ok {
				if l.AccountID != a.Account.ID || l.FarmID != a.FarmID || l.Generation != q.lease.FarmGeneration || p.Revision != revision || p.X != q.x || p.Y != q.y || p.Facing != q.facing {
					return client.ErrModeNotReady
				}
				return nil
			}
			pose, live := q.farm.LatestPose()
			if !live || pose.Generation != q.lease.FarmGeneration || pose.Moving || pose.Revision != revision || pose.X != q.x || pose.Y != q.y || pose.Facing != q.facing {
				return client.ErrModeNotReady
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-deadline.C:
				return client.ErrModeNotReady
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	if q.town != nil {
		if h, ok := api.(*client.HTTP); ok {
			p, l, live := h.FishingTownWitness(a, q.town)
			if live && l == q.lease && p.X == q.x && p.Y == q.y && p.Facing == q.facing {
				return nil
			}
		}
	}
	return client.ErrModeNotReady
}
func fishReadResult(ctx context.Context, res *mmoFishingResult, api client.API, a client.Auth) {
	read := loadMMO(ctx, api, a)
	res.read = true
	res.auth, res.loaded, res.state, res.readErr = read.auth, read.loaded, read.state, read.err
}
func (g *mmoShell) sendFishingIntent(i mmoFishingIntent, replay bool) bool {
	if g.pending != nil || g.auth.AccessToken == "" {
		return false
	}
	api, ok := g.api.(client.FishingAPI)
	if !ok {
		return false
	}
	a := g.auth
	owner := g.commandOwner()
	q := g.fishing.scope
	if replay {
		old, ok := g.fishingRecovery[owner]
		if !ok {
			return false
		}
		i = old
		q = mmoFishingScope{owner: owner, account: a}
	} else {
		fresh, _, ok := g.fishingScopeFresh()
		if !ok || fresh != q {
			return false
		}
		if g.fishingRecovery == nil {
			g.fishingRecovery = make(map[mmoCommandOwner]mmoFishingIntent)
		}
		if _, exists := g.fishingRecovery[owner]; exists {
			return false
		}
		if (i.action == nil) == (i.start == nil) {
			return false
		}
		if i.action != nil {
			copy := *i.action
			i.action = &copy
		}
		if i.start != nil {
			copy := *i.start
			i.start = &copy
		}
		g.fishingRecovery[owner] = i
	}
	if (i.action == nil) == (i.start == nil) {
		return false
	}
	revision := int64(0)
	if i.action != nil {
		revision = i.action.ExpectedRevision
	} else {
		revision = i.start.ExpectedRevision
	}
	baseAPI := g.api
	var cancelFresh *atomic.Bool
	if !replay {
		cancelFresh = &atomic.Bool{}
		g.fishing.cancelFresh = cancelFresh
	}
	g.fishing.open = true
	g.fishing.message = "Đang xác nhận với server…"
	g.start(func(ctx context.Context) mmoResult {
		out := &mmoFishingResult{kind: "intent", owner: owner, original: a, scope: q, replay: replay}
		if err := fishingPreflight(ctx, baseAPI, a, q, revision, replay); err != nil {
			out.err = err
			out.noPost = true
			fishReadResult(ctx, out, baseAPI, a)
			return mmoResult{fishing: out}
		}
		if cancelFresh != nil && cancelFresh.Load() {
			out.noPost = true
			out.err = client.ErrModeNotReady
			fishReadResult(ctx, out, baseAPI, a)
			return mmoResult{fishing: out}
		}
		if i.action != nil {
			v, err := api.FishingAction(ctx, a.AccessToken, q.lease, *i.action)
			out.err = err
			if err == nil {
				out.receipt = &v
			}
		} else {
			v, err := api.FishingStart(ctx, a.AccessToken, q.lease, *i.start)
			out.err = err
			if err == nil {
				out.receipt = &v.Receipt
				out.handle = v.Handle
			}
		}
		// On any failure/recovery, reconcile; no automatic fresh POST. A lost
		// response stays retained even if current GET shows a changed state.
		fishReadResult(ctx, out, baseAPI, a)
		if out.handle != nil && (out.readErr != nil || out.auth != a || out.receipt == nil || out.loaded.Farm.Revision < out.receipt.Revision || !out.loaded.Farm.ModeCommandsBound) {
			c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = api.FishingClose(c, a.AccessToken, q.lease, *out.handle)
			cancel()
			out.handle = nil
		}
		return mmoResult{fishing: out}
	})
	return true
}
func (g *mmoShell) fishIntent(action string, cast uint64, confirm bool) bool {
	id, err := auth.GenerateUUID()
	if err != nil {
		return false
	}
	rev := g.loaded.Farm.Revision
	if action == "start" {
		q := protocol.FishingStartRequest{RequestID: id, ExpectedRevision: rev, Mode: g.fishing.mode}
		return g.sendFishingIntent(mmoFishingIntent{start: &q}, false)
	}
	q := protocol.FishingActionRequest{RequestID: id, ExpectedRevision: rev, Action: action, CastID: cast, Confirm: confirm}
	return g.sendFishingIntent(mmoFishingIntent{action: &q}, false)
}
func (g *mmoShell) fishRuntimeAction(kind string, down bool) bool {
	f := &g.fishing
	if g.pending != nil || f.handle == nil {
		return false
	}
	api, ok := g.api.(client.FishingAPI)
	if !ok {
		return false
	}
	baseAPI := g.api
	a := g.auth
	q := f.scope
	h := *f.handle
	base, mode := f.startRevision, f.mode
	prior := f.view
	if kind != "close" && !g.fishingLive(q) {
		return false
	}
	seq := f.nextSeq
	if kind == "input" {
		if seq >= 1<<63-1 {
			return false
		}
		seq++
		f.nextSeq = seq
	}
	g.start(func(ctx context.Context) mmoResult {
		out := &mmoFishingResult{kind: kind, owner: q.owner, original: a, scope: q, down: down}
		switch kind {
		case "input":
			out.accepted, out.err = api.FishingInput(ctx, a.AccessToken, q.lease, protocol.FishingInputRequest{StartRequestID: h.StartRequestID, Generation: h.Generation, Seq: seq, Down: down})
		case "status":
			out.status, out.err = api.FishingStatus(ctx, a.AccessToken, q.lease, h, base, mode, prior)
			if out.status.Receipt != nil {
				out.receipt = out.status.Receipt
				fishReadResult(ctx, out, baseAPI, a)
			}
		case "close":
			out.err = api.FishingClose(ctx, a.AccessToken, q.lease, h)
			fishReadResult(ctx, out, baseAPI, a)
		}
		return mmoResult{fishing: out}
	})
	return true
}
func (g *mmoShell) fishInstall(out *mmoFishingResult) bool {
	if !out.read {
		return true
	}
	if out.auth.AccessToken == "" || out.auth.Account != g.auth.Account || out.auth.FarmID != g.auth.FarmID {
		g.resetSession()
		g.notice = "Phiên đã hết, đăng nhập lại để đồng bộ câu cá."
		return false
	}
	if out.auth.AccessToken != g.auth.AccessToken {
		g.invalidateMMOModeAuth()
		g.auth = out.auth
		g.fishing.closeRequested = true
	}
	if out.readErr != nil || out.state == nil || out.loaded.Profile.Account != g.auth.Account || out.loaded.Profile.FarmID != g.auth.FarmID || out.loaded.Farm.FarmID != g.auth.FarmID || out.loaded.Farm.Revision < max(g.lastRevision, g.acknowledgedFloor[out.owner]) {
		g.hideMMOPreview()
		if g.indoor.mode != "" {
			g.recoverIndoorView()
		} else if g.town.mode != "" {
			g.recoverTownCommandView()
		} else {
			g.closeFarmMovement()
		}
		return false
	}
	return g.installMMOSnapshot(out.loaded, out.state)
}
func (g *mmoShell) finishFishing(out *mmoFishingResult) {
	if out == nil || g.commandOwner() != out.owner || g.auth != out.original {
		return
	}
	f := &g.fishing
	if out.receipt != nil {
		if g.acknowledgedFloor == nil {
			g.acknowledgedFloor = make(map[mmoCommandOwner]int64)
		}
		g.acknowledgedFloor[out.owner] = max(g.acknowledgedFloor[out.owner], out.receipt.Revision)
	}
	if out.kind == "intent" {
		f.cancelFresh = nil
		if out.receipt != nil || fishingTerminal(out.err) && !out.noPost || out.noPost && !out.replay {
			delete(g.fishingRecovery, out.owner)
		}
		if !g.fishInstall(out) {
			g.fishing = mmoFishingRuntime{}
			return
		}
		if out.handle != nil {
			f.handle = out.handle
			f.startRevision = out.receipt.Revision - 1
			f.view = nil
			f.nextSeq = 0
			f.neutral = false
			f.held = false
			f.sentDown = false
			f.pressQueued = time.Time{}
			f.mouseArmed = false
			f.nextStatus = time.Time{}
			f.message = "Chờ cá cắn · thả Space trước khi kéo"
			f.confirm = ""
			if !g.fishingLive(f.scope) {
				f.closeRequested = true
			}
			return
		}
		f.confirm = ""
		if _, pending := g.fishingRecovery[out.owner]; pending {
			f.message = "Chưa xác nhận lệnh. R gửi lại đúng receipt; không thả câu mới."
			return
		}
		if out.err != nil {
			f.message = "Server chưa chấp nhận thao tác. Chọn lại sau khi đồng bộ."
		} else {
			f.message = "Đã đồng bộ kết quả câu cá."
		}
		if q, _, ok := g.fishingScopeFresh(); ok {
			f.scope = q
		} else {
			f.closeRequested = true
		}
		return
	}
	if out.kind == "input" {
		if out.err != nil || !out.accepted {
			f.closeRequested = true
		} else {
			f.sentDown = out.down
		}
		return
	}
	if out.kind == "status" {
		if out.err != nil {
			f.closeRequested = true
			return
		}
		if out.status.View != nil {
			f.view = out.status.View
			return
		}
		f.handle = nil
		f.view = nil
		if !g.fishInstall(out) {
			g.fishing = mmoFishingRuntime{}
			return
		}
		f.message = "Server đã xác nhận cá. Thu hoặc thả trên bản lưu mới."
		f.neutral = false
		f.held = false
		f.sentDown = false
		if q, _, ok := g.fishingScopeFresh(); ok {
			f.scope = q
		} else {
			f.closeRequested = true
		}
		return
	}
	if out.kind == "close" {
		f.handle = nil
		f.view = nil
		ok := g.fishInstall(out)
		g.fishing = mmoFishingRuntime{}
		g.inputFocusBlocked = true
		g.town.requireNeutral = true
		if ok && out.err == nil {
			g.notice = "Đã đồng bộ nông trại sau khi thu dây câu."
		} else if ok {
			g.notice = "Đã đọc tiến trình; chưa xác nhận đóng lượt câu. Không có phần thưởng tự động."
		} else if g.auth.AccessToken != "" {
			g.notice = "Chưa xác minh kết quả. Đồng bộ lại trước khi tiếp tục."
		}
	}
}

var mmoFishActionBox = box{730, 285, 185, 40}
var mmoFishCloseBox = box{365, 285, 165, 40}

func (f *mmoFishingRuntime) physicalDown() bool {
	raw := fishingRaw(false)
	if !e.IsMouseButtonPressed(e.MouseButtonLeft) {
		f.mouseArmed = false
	} else if inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		x, y := e.CursorPosition()
		f.mouseArmed = mmoFishActionBox.contains(x, y)
	}
	return raw.Keyboard || raw.Pad || f.mouseArmed
}
func mmoFishCloseClick() bool {
	x, y := e.CursorPosition()
	return inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) && mmoFishCloseBox.contains(x, y)
}

func (g *mmoShell) updateMMOFishing(inputReady bool, now time.Time) bool {
	f := &g.fishing
	_, recovering := g.fishingRecovery[g.commandOwner()]
	if !f.open && !recovering {
		if inputReady && inpututil.IsKeyJustPressed(e.KeyF) && g.fishOpen() {
			return true
		}
		return false
	}
	g.fishingStop()
	if g.town.mode == "town" {
		g.pollTownStream()
	} else if g.movement.socket != nil {
		if p, ok := g.movement.socket.LatestPose(); ok {
			g.acceptFarmPose(p)
		}
	}
	if !inputReady || !e.IsFocused() || mmoMovementInputDown() || townDirection() != protocol.DirectionStop || mmoFishCloseClick() || inpututil.IsKeyJustPressed(e.KeyEscape) || inpututil.IsKeyJustPressed(e.KeyF) {
		f.closeRequested = true
		if f.cancelFresh != nil {
			f.cancelFresh.Store(true)
		}
		f.mouseArmed = false
		f.pressQueued = time.Time{}
	}
	// The retained intent is installed before a fresh Start is dispatched.
	// Focus-loss must still cancel its returned handle even if the receipt
	// or owned GET is not finished. Only the exact durable UUID remains.
	if recovering {
		if inputReady && g.pending == nil && inpututil.IsKeyJustPressed(e.KeyR) {
			g.sendFishingIntent(mmoFishingIntent{}, true)
		}
		if inputReady && g.pending == nil && inpututil.IsKeyJustPressed(e.KeyEscape) {
			g.logout()
		}
		return true
	}
	if f.handle != nil && !g.fishingLive(f.scope) {
		f.closeRequested = true
	}
	if f.closeRequested {
		if g.pending == nil {
			if f.handle != nil {
				g.fishRuntimeAction("close", false)
			} else {
				g.fishing = mmoFishingRuntime{}
				g.inputFocusBlocked = true
				g.town.requireNeutral = true
			}
		}
		return true
	}
	held := f.physicalDown()
	edge := held && !f.held
	f.held = held
	if !held {
		f.neutral = true
		f.pressQueued = time.Time{}
	}
	if f.handle != nil {
		if edge && f.neutral && !f.sentDown {
			f.pressQueued = now
		}
		if g.pending != nil {
			return true
		}
		freshEdge := held && !f.sentDown && !f.pressQueued.IsZero() && now.Sub(f.pressQueued) <= 150*time.Millisecond
		if f.neutral && (freshEdge || (!held && f.sentDown)) {
			if g.fishRuntimeAction("input", held) {
				f.pressQueued = time.Time{}
				return true
			}
		}
		if !f.nextStatus.After(now) {
			f.nextStatus = now.Add(100 * time.Millisecond)
			g.fishRuntimeAction("status", false)
		}
		return true
	}
	if g.pending != nil || !inputReady {
		return true
	}
	q, cp, ok := g.fishingScopeFresh()
	if !ok {
		return true
	}
	if q != f.scope {
		f.closeRequested = true
		return true
	}
	view, rod, err := g.preview.s.FishingStatus()
	if err != nil {
		return true
	}
	if f.confirm != "" {
		if f.confirmState != g.preview.s || f.confirmRevision != g.loaded.Farm.Revision {
			f.confirm = ""
			f.closeRequested = true
			return true
		}
		if inpututil.IsKeyJustPressed(e.KeyEnter) || (f.neutral && edge) {
			switch f.confirm {
			case "introduce":
				if !rod && cp.FishingCanIntroduce(r.FishingInput{Facing: mmoFishingFacing(q.facing)}) {
					g.fishIntent("introduce", 0, true)
				}
			case "release":
				if view.Pending != nil && view.Pending.CastID == f.confirmCast {
					g.fishIntent("release", f.confirmCast, true)
				}
			}
		}
		return true
	}
	if view.Pending != nil {
		if inpututil.IsKeyJustPressed(e.KeyDelete) {
			f.confirm = "release"
			f.confirmCast = view.Pending.CastID
			f.confirmState = g.preview.s
			f.confirmRevision = g.loaded.Farm.Revision
			f.message = "Thả cá về nước? Enter xác nhận · Esc hủy"
		} else if f.neutral && (edge || inpututil.IsKeyJustPressed(e.KeyEnter)) {
			g.fishIntent("claim", view.Pending.CastID, false)
		}
		return true
	}
	if inpututil.IsKeyJustPressed(e.KeyJ) {
		if f.mode == "standard" {
			f.mode = "easy"
		} else {
			f.mode = "standard"
		}
		return true
	}
	if rod && edge && f.neutral {
		if _, ok := cp.FishingSpotAt(mmoFishingFacing(q.facing)); ok {
			g.fishIntent("start", 0, false)
		}
	}
	return true
}

// Show the actual F action only when the existing interactive eligibility
// accepts the mode/pose and a checked fishing spot or pending catch exists.
// This is presentation-only; no new input route, action or ticket.
func (g *mmoShell) mmoFishingHint() string {
	if g.fishingLocked() || !g.fishCanOpen() {
		return ""
	}
	q, cp, ok := g.fishingScopeFresh()
	if !ok {
		return ""
	}
	view, rod, err := g.preview.s.FishingStatus()
	if err != nil {
		return ""
	}
	if view.Pending != nil && rod {
		return "F · Thu cá"
	}
	_, spot := cp.FishingSpotAt(mmoFishingFacing(q.facing))
	if !spot {
		return ""
	}
	if rod {
		return "F · Câu cá"
	}
	if q.town != nil && cp.FishingCanIntroduce(r.FishingInput{Facing: mmoFishingFacing(q.facing)}) {
		return "F · Nhận cần câu"
	}
	return ""
}
func mmoFishingControls(confirm, mode string, phase r.FishingPhase, active, pending bool) (action, close, help string) {
	difficulty := "Thường"
	if mode == "easy" {
		difficulty = "Dễ"
	}
	switch {
	case confirm == "introduce":
		return "Nhận cần", "Hủy", "Enter hoặc bấm Nhận cần · Esc hủy"
	case confirm == "release":
		return "Xác nhận thả", "Hủy", "Enter hoặc bấm Xác nhận thả · Esc hủy"
	case pending && !active:
		return "Thu cá", "Đóng", "Enter thu · Delete xem xác nhận thả"
	case active:
		switch phase {
		case r.FishingWaiting:
			action = "Chờ cá cắn"
		case r.FishingBite:
			action = "Nhấn Space"
		case r.FishingReeling:
			action = "Kéo · Space"
		default:
			action = "Space"
		}
		return action, "Thu dây", "Độ khó: " + difficulty + " · Esc thu dây"
	default:
		return "Thả câu", "Đóng", "Độ khó: " + difficulty + " · J đổi · F đóng"
	}
}
func (g *mmoShell) drawMMOFishing(dst *e.Image) {
	f := &g.fishing
	_, recovery := g.fishingRecovery[g.commandOwner()]
	if !f.open && !recovery {
		return
	}
	b := box{340, 100, 600, 240}
	mmoRect(dst, b, cream)
	mmoBorder(dst, b, ink)
	g.ui.label(dst, 365, 117, "Câu cá online", 25, ink)
	msg := f.message
	pendingCatch := false
	var phase r.FishingPhase
	if recovery {
		msg = "Lệnh chưa xác nhận · R kiểm tra lệnh cũ · Esc đăng xuất"
	} else if f.view != nil {
		v := f.view
		phase = r.FishingPhase(v.Phase)
		switch phase {
		case r.FishingWaiting:
			msg = "Chờ cá cắn…"
		case r.FishingBite:
			msg = "Cá cắn! Nhấn Space khi thấy báo!"
		case r.FishingReeling:
			msg = fmt.Sprintf("Kéo đúng nhịp · vòng %d · trúng %d", v.ReelRound, v.ReelHits)
		}
		if v.Deadline > v.Tick {
			g.ui.label(dst, 365, 213, fmt.Sprintf("Còn %.1fs · Esc thu dây", float64(v.Deadline-v.Tick)/60), 18, ink)
		}
		if r.FishingPhase(v.Phase) == r.FishingReeling && v.ReelTargetEnd > v.ReelTargetStart {
			start := v.Deadline - 90
			if start < 0 {
				start = 0
			}
			span := max(int64(1), v.Deadline-start)
			px := func(t int64) float64 { return 365 + 550*float64(max(int64(0), min(span, t-start)))/float64(span) }
			fill(dst, 365, 245, 550, 18, track)
			fill(dst, px(v.ReelTargetStart), 245, px(v.ReelTargetEnd)-px(v.ReelTargetStart), 18, mint)
			fill(dst, px(v.Tick)-2, 242, 4, 24, maize)
		}
	} else if g.preview != nil {
		if v, _, err := g.preview.s.FishingStatus(); err == nil && v.Pending != nil {
			pendingCatch = true
			if f.confirm == "" {
				msg = fmt.Sprintf("Cá %s ×%d đang chờ nhận", fishItem(v.Pending).Name(), v.Pending.Quantity)
			}
		}
	}
	g.ui.fitLabel(dst, 365, 163, 550, msg, 19, ink)
	if !recovery {
		action, close, help := mmoFishingControls(f.confirm, f.mode, phase, f.handle != nil, pendingCatch)
		g.ui.fitLabel(dst, 365, 190, 550, help, 17, ink)
		g.button(dst, mmoFishCloseBox, close, false)
		g.button(dst, mmoFishActionBox, action, false)
	}
}
