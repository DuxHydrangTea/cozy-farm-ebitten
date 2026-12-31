//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"errors"
	"net/http"
	"sync/atomic"
	"time"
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
	if q.town == nil || g.town.mode != "town" || g.town.conn != q.town || !g.town.hasFrame || !freshTownFrame(g.clock.retry.now(), g.town.frame) || !g.town.pump.stopped() {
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
	if g.gameplayPolicy(actionFish) != inputAllowed {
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
