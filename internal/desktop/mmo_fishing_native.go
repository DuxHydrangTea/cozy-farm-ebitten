//go:build !js

package desktop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sync/atomic"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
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

// Status retries are local read reconciliation, never new gameplay input.
// The key is the exact already-live owner/auth/socket/handle/base/mode.
type mmoFishingStatusKey struct {
	scope  mmoFishingScope
	handle protocol.FishingHandleRequest
	base   int64
	mode   string
}
type mmoFishingStatusRetry struct {
	key           mmoFishingStatusKey
	failures      int
	due, deadline time.Time
}

const (
	mmoFishStatusRetryDelay  = 100 * time.Millisecond
	mmoFishStatusRetryWindow = 500 * time.Millisecond
	mmoFishStatusMaxAttempts = 3
)

func fishingStatusTransient(err error) bool {
	var h *client.Error
	return errors.As(err, &h) && ((h.Status == http.StatusServiceUnavailable && h.Code == string(protocol.CodeUnavailable)) || (h.Status == http.StatusTooManyRequests && h.Code == string(protocol.CodeRateLimited)))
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
	statusRelease   bool // actual release observed during stale status, never a queued down
	mouseArmed      bool
	nextSeq         uint64
	nextStatus      time.Time
	statusRetry     mmoFishingStatusRetry
	startRevision   int64
	handle          *protocol.FishingHandleRequest
	view            *protocol.FishingView
	closeRequested  bool
	cancelFresh     *atomic.Bool
}
type mmoFishingResult struct {
	kind           string
	owner          mmoCommandOwner
	original       client.Auth
	origin         client.API // original transport only; never send old credentials to a replacement endpoint
	scope          mmoFishingScope
	receipt        *client.FishingReceipt
	handle         *protocol.FishingHandleRequest
	status         client.FishingStatusResult
	statusKey      mmoFishingStatusKey
	down           bool
	accepted       bool
	err            error
	noPost         bool
	replay         bool
	read           bool
	auth           client.Auth
	loaded         client.Loaded
	state          *r.State
	readErr        error
	startDiscarded bool
	startCloseErr  error
}

func mmoFishingFacing(d protocol.Direction) r.FishingFacing {
	if !d.IsMoving() {
		return 0
	}
	switch d.CardinalFacing() {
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

// Ephemeral geometry: never expose the borrowed State to gameplay mutation.
// Town still has its original detached scene projection, including the
// introduce query's existing fishing binding semantics.
type mmoFishingGeometry struct {
	state  *r.State
	feet   world.Vec
	town   bool
	facing r.FishingFacing
}

func (v mmoFishingGeometry) spot() (r.FishingSpot, bool) {
	return v.state.FishingSpotAtPosition(v.feet, v.facing)
}

func (v mmoFishingGeometry) canIntroduce() bool {
	return v.town && v.state.FishingCanIntroduce(r.FishingInput{Facing: v.facing})
}

func (g *mmoShell) fishingScopeFresh() (mmoFishingScope, mmoFishingGeometry, bool) {
	a := g.auth
	q := mmoFishingScope{owner: g.commandOwner(), account: a}
	if g.preview == nil || g.preview.s == nil || !g.loaded.Farm.ModeCommandsBound || g.loaded.Profile.Account != a.Account || g.loaded.Profile.FarmID != a.FarmID || g.loaded.Farm.FarmID != a.FarmID || g.loaded.Farm.Revision != g.lastRevision || g.loaded.Farm.Revision < g.acknowledgedFloor[q.owner] {
		return q, mmoFishingGeometry{}, false
	}
	if g.town.mode == "town" {
		cp, ok := g.townCommandProjection()
		if !ok {
			return q, mmoFishingGeometry{}, false
		}
		lease, ok := g.town.conn.FishingModeLease()
		if !ok {
			return q, mmoFishingGeometry{}, false
		}
		f := g.town.frame.Self
		q.lease = lease
		q.town = g.town.conn
		q.x = f.X
		q.y = f.Y
		q.facing = f.Facing
		return q, mmoFishingGeometry{state: cp, feet: world.Vec{X: q.x, Y: q.y}, town: true, facing: mmoFishingFacing(q.facing)}, true
	}
	v, ok := g.plainFarmView()
	if !ok {
		return q, mmoFishingGeometry{}, false
	}
	q.farm = g.movement.socket
	q.lease.FarmGeneration = v.lease.Generation
	q.x = v.position.X
	q.y = v.position.Y
	q.facing = v.facing
	return q, mmoFishingGeometry{state: v.state, feet: v.position, facing: mmoFishingFacing(q.facing)}, true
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
	q, geometry, ok := g.fishingScopeFresh()
	if !ok {
		return false
	}
	view, rod, err := g.preview.s.FishingStatus()
	if err != nil {
		return false
	}
	_, spot := geometry.spot()
	if view.Pending == nil && !spot {
		return false
	}
	intro := !rod && geometry.canIntroduce()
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

const (
	fishStartReadAttempts = 3
	fishStartReadWindow   = 650 * time.Millisecond
	fishStartReadDelay    = 100 * time.Millisecond
)

// Original auth only: a live Start handle cannot be rebound to a newly
// refreshed token/session after its acknowledged receipt. Validate the
// separately owned GET and canonical snapshot before presenting anything.
func fishReadExactOwned(ctx context.Context, api client.API, a client.Auth, res *mmoFishingResult) {
	res.read = true
	res.auth = a
	res.loaded = client.Loaded{}
	res.state = nil
	res.readErr = nil
	me, err := api.Me(ctx, a.AccessToken)
	if err == nil && (me.Account != a.Account || me.FarmID != a.FarmID || me.AppearanceID != protocol.DefaultAppearanceKey) {
		err = client.ErrIdentity
	}
	if err != nil {
		res.readErr = err
		if client.IsUnauthenticated(err) || errors.Is(err, client.ErrIdentity) {
			res.auth = client.Auth{}
		}
		return
	}
	f, err := api.Farm(ctx, a.AccessToken)
	if err == nil && f.FarmID != a.FarmID {
		err = client.ErrIdentity
	}
	if err != nil {
		res.readErr = err
		if client.IsUnauthenticated(err) || errors.Is(err, client.ErrIdentity) {
			res.auth = client.Auth{}
		}
		return
	}
	res.loaded = client.Loaded{Profile: me, Farm: f}
	if !f.ModeCommandsBound {
		res.readErr = client.ErrModeNotReady
		return
	}
	if res.receipt != nil && f.Revision < res.receipt.Revision {
		res.readErr = client.ErrResponse
		return
	}
	res.state, res.readErr = decodeMMOFarm(f)
}

// Worker-side proof for the exact original live socket and owner. This
// does not read or mutate mmoShell from a worker, and intentionally does
// not use a refreshed token or a replacement connection.
func fishAckScopeLive(api client.API, a client.Auth, q mmoFishingScope) bool {
	if q.account != a || q.owner != (mmoCommandOwner{account: a.Account.ID, farm: a.FarmID}) {
		return false
	}
	if q.farm != nil && q.town == nil && q.lease.TownGeneration == 0 && q.lease.FarmGeneration != 0 {
		p, ok := q.farm.LatestPose()
		l, live := q.farm.CadenceLease()
		return ok && live && l.AccountID == a.Account.ID && l.FarmID == a.FarmID && l.Generation == q.lease.FarmGeneration && p.Generation == l.Generation && !p.Moving && p.X == q.x && p.Y == q.y && p.Facing == q.facing
	}
	if q.town != nil && q.farm == nil && q.lease.FarmGeneration == 0 && q.lease.TownGeneration != 0 {
		h, ok := api.(*client.HTTP)
		if !ok {
			return false
		}
		p, l, live := h.FishingTownWitness(a, q.town)
		return live && l == q.lease && p.X == q.x && p.Y == q.y && p.Facing == q.facing
	}
	return false
}

// Only an exact successful fresh Start ACK may retain a live attempt while
// retrying a transient owned GET. No Start/preflight/input/action is replayed.
func fishStartAckMatches(res *mmoFishingResult, request *protocol.FishingStartRequest) bool {
	return request != nil && request.RequestID != "" && request.ExpectedRevision >= 0 && request.ExpectedRevision < 1<<63-1 && !res.replay && res.err == nil && res.receipt != nil && res.receipt.Revision == request.ExpectedRevision+1 && res.handle != nil && res.handle.StartRequestID == request.RequestID && res.handle.Generation > 0 && res.handle.Generation <= 1<<63-1 && res.scope.owner == res.owner && res.scope.account == res.original && (res.scope.lease.FarmGeneration != 0) != (res.scope.lease.TownGeneration != 0)
}
func fishStartAckCanceled(ctx context.Context, api client.API, a client.Auth, res *mmoFishingResult, cancelFresh *atomic.Bool) bool {
	return ctx.Err() != nil || cancelFresh == nil || cancelFresh.Load() || !fishAckScopeLive(api, a, res.scope)
}

// Bound three owned read attempts including the first one. On cancellation
// or loss of original authority, stop live-handle reconciliation immediately.
// A newer valid read is authoritative but cannot prove the original attempt
// is still live (e.g. catch-up retired it), so do not rearm that handle.
func fishReadStartAck(ctx context.Context, res *mmoFishingResult, api client.API, a client.Auth, cancelFresh *atomic.Bool) (keep, canceled bool) {
	op, stop := context.WithTimeout(ctx, fishStartReadWindow)
	defer stop()
	for attempt := 0; attempt < fishStartReadAttempts; attempt++ {
		if fishStartAckCanceled(ctx, api, a, res, cancelFresh) {
			return false, true
		}
		if op.Err() != nil {
			if !res.read {
				res.read = true
				res.auth = a
				res.readErr = client.ErrTransport
			}
			return false, false
		}
		fishReadExactOwned(op, api, a, res)
		if fishStartAckCanceled(ctx, api, a, res, cancelFresh) {
			return false, true
		}
		if op.Err() != nil {
			return false, false
		}
		if res.readErr == nil {
			return res.loaded.Farm.Revision == res.receipt.Revision, false
		}
		if res.auth != a || !fishingStatusTransient(res.readErr) || attempt+1 >= fishStartReadAttempts {
			return false, false
		}
		timer := time.NewTimer(fishStartReadDelay)
		select {
		case <-op.Done():
			timer.Stop()
			return false, false
		case <-timer.C:
		}
	}
	return false, false
}

const (
	fishCloseAttempts = 3
	fishCloseWindow   = 650 * time.Millisecond
	fishCloseDelay    = 100 * time.Millisecond
)

// Close only the exact old handle with its captured original transport,
// auth and lease. A recognized admission rejection (503/429) may retry the
// same cancellation within a short bound; a transport/malformed/other
// response is uncertain or terminal, never retried. No new attempt is
// armed, no entitlement is created, and even a confirmed close does not
// prove that no catch was committed. Read owned state after final close.
func (res *mmoFishingResult) closeReturnedHandle() error {
	if res == nil || res.handle == nil {
		return nil
	}
	fish, ok := res.origin.(client.FishingAPI)
	if !ok {
		return client.ErrModeNotReady
	}
	a, lease, handle := res.original, res.scope.lease, *res.handle
	// Cleanup may outlive a canceled UI worker, but only for this exact
	// already-authorized old handle and this bounded cancellation window.
	op, stop := context.WithTimeout(context.Background(), fishCloseWindow)
	defer stop()
	var last error
	for attempt := 0; attempt < fishCloseAttempts; attempt++ {
		if op.Err() != nil {
			if last != nil {
				return last
			}
			return client.ErrTransport
		}
		last = fish.FishingClose(op, a.AccessToken, lease, handle)
		if last == nil || !fishingStatusTransient(last) || attempt+1 >= fishCloseAttempts {
			return last
		}
		timer := time.NewTimer(fishCloseDelay)
		select {
		case <-op.Done():
			timer.Stop()
			return last
		case <-timer.C:
		}
	}
	return last
}

func fishDiscardStartAck(ctx context.Context, res *mmoFishingResult, api client.API, a client.Auth, canceled bool) {
	res.startDiscarded = true
	res.startCloseErr = res.closeReturnedHandle()
	res.handle = nil
	if canceled && ctx.Err() == nil && (!res.read || res.auth == a) {
		// Once canceled there is no live handle to bind. One separate
		// owned read after the close attempt provides coherent state
		// (including a possible pending catch), never live-mode retries.
		op, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		fishReadExactOwned(op, api, a, res)
	}
	if !res.read {
		res.read = true
		res.auth = a
		res.readErr = client.ErrTransport
	}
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
		out := &mmoFishingResult{kind: "intent", owner: owner, original: a, origin: baseAPI, scope: q, replay: replay}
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
		// A valid fresh Start ACK and live handle have a special bounded
		// read-only reconciliation path. Every other operation retains
		// the existing one-shot owned read / receipt-only recovery.
		if fishStartAckMatches(out, i.start) {
			keep, canceled := fishReadStartAck(ctx, out, baseAPI, a, cancelFresh)
			if !keep {
				fishDiscardStartAck(ctx, out, baseAPI, a, canceled || fishStartAckCanceled(ctx, baseAPI, a, out, cancelFresh))
			}
		} else {
			fishReadResult(ctx, out, baseAPI, a)
			if out.handle != nil {
				// Never send a cancellation for an unrelated handle an
				// invalid adapter might return. Only exact original Start
				// identity on its original live lease may be closed.
				out.startDiscarded = true
				out.startCloseErr = client.ErrResponse
				if i.start != nil && !replay && out.handle.StartRequestID == i.start.RequestID && out.handle.Generation > 0 && out.handle.Generation <= 1<<63-1 {
					out.startCloseErr = out.closeReturnedHandle()
				}
				out.handle = nil
			}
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
	if kind != "close" && (f.closeRequested || g.inputFocusBlocked || !g.fishingLive(q)) {
		return false
	}
	if kind != "close" && f.statusRetry.failures != 0 && !time.Now().Before(f.statusRetry.deadline) {
		f.statusRetry = mmoFishingStatusRetry{}
		f.closeRequested = true
		return false
	}
	statusKey := mmoFishingStatusKey{scope: q, handle: h, base: base, mode: mode}
	var statusDeadline time.Time
	if kind == "status" && f.statusRetry.failures != 0 {
		retry := f.statusRetry
		now := time.Now()
		if retry.key != statusKey || !now.Before(retry.deadline) || retry.failures >= mmoFishStatusMaxAttempts {
			f.statusRetry = mmoFishingStatusRetry{}
			f.closeRequested = true
			return false
		}
		if now.Before(retry.due) {
			return false
		}
		statusDeadline = retry.deadline
	}
	seq := f.nextSeq
	if kind == "input" {
		if down && f.statusRetry.failures != 0 {
			return false
		}
		if seq >= 1<<63-1 {
			return false
		}
		seq++
		f.nextSeq = seq
	}
	g.start(func(ctx context.Context) mmoResult {
		out := &mmoFishingResult{kind: kind, owner: q.owner, original: a, origin: baseAPI, scope: q, down: down}
		switch kind {
		case "input":
			out.accepted, out.err = api.FishingInput(ctx, a.AccessToken, q.lease, protocol.FishingInputRequest{StartRequestID: h.StartRequestID, Generation: h.Generation, Seq: seq, Down: down})
		case "status":
			out.statusKey = statusKey
			query := ctx
			var cancel context.CancelFunc
			if !statusDeadline.IsZero() {
				query, cancel = context.WithDeadline(ctx, statusDeadline)
			}
			out.status, out.err = api.FishingStatus(query, a.AccessToken, q.lease, h, base, mode, prior)
			if cancel != nil {
				cancel()
			}
			// Error envelopes cannot create a receipt, view or reward.
			if out.err == nil && ((out.status.View == nil) == (out.status.Receipt == nil)) {
				out.err = client.ErrResponse
			}
			if out.err == nil && out.status.Receipt != nil {
				out.receipt = out.status.Receipt
				fishReadResult(ctx, out, baseAPI, a)
			}
		case "close":
			out.handle = &h
			out.err = out.closeReturnedHandle()
			out.handle = nil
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
func sameFishingOrigin(a, b client.API) bool {
	if a == nil || b == nil {
		return false
	}
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	return va.Type() == vb.Type() && va.Comparable() && vb.Comparable() && a == b
}
func (g *mmoShell) discardLateFishingStart(out *mmoFishingResult) {
	api := out.origin
	q, a, owner := out.scope, out.original, out.owner
	h := *out.handle
	g.fishing.handle = nil
	g.fishing.view = nil
	g.fishing.closeRequested = true
	g.start(func(ctx context.Context) mmoResult {
		v := &mmoFishingResult{kind: "close", owner: owner, original: a, origin: api, scope: q, handle: &h}
		v.err = v.closeReturnedHandle()
		v.handle = nil
		fishReadExactOwned(ctx, api, a, v)
		return mmoResult{fishing: v}
	})
}
func (g *mmoShell) finishFishing(out *mmoFishingResult) {
	if out == nil {
		return
	}
	if g.commandOwner() != out.owner || g.auth != out.original || out.origin != nil && !sameFishingOrigin(g.api, out.origin) {
		if out.handle != nil {
			go out.closeReturnedHandle()
		}
		if out.origin != nil && !sameFishingOrigin(g.api, out.origin) && g.auth == out.original && g.commandOwner() == out.owner {
			// Endpoint was replaced while this worker held the old auth.
			// Neither its read nor its old credentials are valid here.
			g.resetSession()
			g.notice = "Kết nối đã thay đổi. Đăng nhập lại để đồng bộ câu cá."
		}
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
		canceled := f.closeRequested || g.inputFocusBlocked || (f.cancelFresh != nil && f.cancelFresh.Load())
		f.cancelFresh = nil
		if out.receipt != nil || fishingTerminal(out.err) && !out.noPost || out.noPost && !out.replay {
			delete(g.fishingRecovery, out.owner)
		}
		if out.handle != nil && (canceled || f.scope != out.scope || !g.fishingLive(out.scope)) {
			// UI may observe cancellation after the worker's last check.
			// Close the exact returned handle without exposing/arming it.
			g.discardLateFishingStart(out)
			return
		}
		if out.startDiscarded {
			ok := g.fishInstall(out)
			g.fishing = mmoFishingRuntime{}
			g.inputFocusBlocked = true
			g.town.requireNeutral = true
			if ok && out.startCloseErr == nil {
				g.notice = "Đã thu dây câu và đồng bộ nông trại."
			} else if ok {
				g.notice = "Đã đọc tiến trình; chưa xác nhận đóng lượt câu."
			} else if g.auth.AccessToken != "" {
				if out.startCloseErr != nil {
					g.notice = "Chưa xác nhận đóng lượt câu; tiến trình chưa xác minh. Đang tự xác minh."
				} else {
					g.notice = "Chưa xác minh được tiến trình sau lượt câu. Đang tự xác minh."
				}
			}
			return
		}
		if !g.fishInstall(out) {
			if out.handle != nil {
				go out.closeReturnedHandle()
			}
			g.fishing = mmoFishingRuntime{}
			return
		}
		if out.handle != nil {
			if g.auth != out.original || !g.fishingLive(out.scope) {
				g.discardLateFishingStart(out)
				return
			}
			f.handle = out.handle
			f.startRevision = out.receipt.Revision - 1
			f.view = nil
			f.nextSeq = 0
			f.neutral = false
			f.held = false
			f.sentDown = false
			f.pressQueued = time.Time{}
			f.statusRelease = false
			f.mouseArmed = false
			f.nextStatus = time.Time{}
			f.statusRetry = mmoFishingStatusRetry{}
			f.message = "Chờ cá cắn · thả Space trước khi kéo"
			f.confirm = ""
			return
		}
		f.confirm = ""
		if _, pending := g.fishingRecovery[out.owner]; pending {
			f.message = "Chưa xác nhận lệnh. Đang tự xác minh receipt; không thả câu mới."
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
			if !out.down {
				f.statusRelease = false
			}
		}
		return
	}
	if out.kind == "status" {
		current := f.handle != nil && out.statusKey == (mmoFishingStatusKey{scope: f.scope, handle: *f.handle, base: f.startRevision, mode: f.mode})
		if out.err != nil {
			// Only read-only status rejection with an exact recognized
			// transient code is eligible; never retry input/start/close.
			now := time.Now()
			retry := f.statusRetry
			if current && f.open && !f.closeRequested && !g.inputFocusBlocked && g.fishingLive(f.scope) && fishingStatusTransient(out.err) {
				if retry.failures == 0 {
					retry = mmoFishingStatusRetry{key: out.statusKey, deadline: now.Add(mmoFishStatusRetryWindow)}
				}
				retry.failures++
				retry.due = now.Add(mmoFishStatusRetryDelay)
				if retry.key == out.statusKey && retry.failures < mmoFishStatusMaxAttempts && retry.due.Before(retry.deadline) {
					f.statusRetry = retry
					f.nextStatus = retry.due
					// A queued press before a rejected status is not a
					// new physical edge. Keep genuine held/release state.
					f.pressQueued = time.Time{}
					if f.held && !f.sentDown {
						f.neutral = false
					}
					if !f.held && f.sentDown {
						f.statusRelease = true
					}
					return
				}
			}
			f.statusRetry = mmoFishingStatusRetry{}
			f.closeRequested = true
			return
		}
		f.statusRetry = mmoFishingStatusRetry{}
		if !current {
			// Never display a stale view or rearm a replaced handle.
			// A genuine landed receipt still supplied its floor above.
			f.closeRequested = true
			if out.receipt != nil {
				g.fishInstall(out)
			}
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
		f.statusRelease = false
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
			if out.err != nil {
				g.notice = "Chưa xác nhận đóng lượt câu; tiến trình chưa xác minh. Đang tự xác minh."
			} else {
				g.notice = "Chưa xác minh kết quả. Đang tự xác minh trước khi tiếp tục."
			}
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

// Observe the actual physical edge. A status failure makes the displayed
// phase stale, so a new press observed during the retry window is discarded
// and must be released before a later press can arm. An accepted previous
// down must still be released when the player actually releases, even when
// a subsequent press during the stale window is intentionally ignored.
func (f *mmoFishingRuntime) observeFishingPhysical(held bool, now time.Time) bool {
	edge := held && !f.held
	f.held = held
	if !held {
		f.neutral = true
		f.pressQueued = time.Time{}
	}
	if f.handle != nil {
		if f.statusRetry.failures != 0 {
			f.pressQueued = time.Time{}
			if held && !f.sentDown {
				f.neutral = false
			}
			if !held && f.sentDown {
				f.statusRelease = true
			}
		} else if edge && f.neutral && !f.sentDown && !f.statusRelease {
			f.pressQueued = now
		}
	}
	return edge
}
func (f *mmoFishingRuntime) physicalFishingInput(held bool, now time.Time) (down, ready bool) {
	if f.sentDown && (f.statusRelease || !held) {
		return false, true
	}
	if f.statusRetry.failures != 0 {
		return false, false
	}
	freshEdge := held && !f.sentDown && !f.pressQueued.IsZero() && now.Sub(f.pressQueued) <= 150*time.Millisecond
	return true, f.neutral && freshEdge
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
		// Esc during receipt recovery never retires the authenticated session.
		return true
	}
	if f.handle != nil && !g.fishingLive(f.scope) {
		f.closeRequested = true
	}
	if f.statusRetry.failures != 0 && !time.Now().Before(f.statusRetry.deadline) && g.pending == nil {
		f.statusRetry = mmoFishingStatusRetry{}
		f.closeRequested = true
	}
	if f.closeRequested {
		f.statusRetry = mmoFishingStatusRetry{}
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
	edge := f.observeFishingPhysical(held, now)
	if f.handle != nil {
		if g.pending != nil {
			return true
		}
		if down, ready := f.physicalFishingInput(held, now); ready {
			if g.fishRuntimeAction("input", down) {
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
	q, geometry, ok := g.fishingScopeFresh()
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
				if !rod && geometry.canIntroduce() {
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
		if _, ok := geometry.spot(); ok {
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
	_, geometry, ok := g.fishingScopeFresh()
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
	_, spot := geometry.spot()
	if !spot {
		return ""
	}
	if rod {
		return "F · Câu cá"
	}
	if geometry.canIntroduce() {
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
		msg = "Đang tự xác minh lệnh cũ · Esc: quay lại"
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
