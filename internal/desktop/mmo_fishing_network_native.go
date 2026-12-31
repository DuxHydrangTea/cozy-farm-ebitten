//go:build !js

package desktop

import (
	"context"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"errors"
	"net/http"
	"sync/atomic"
	"time"
)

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
			return out
		}
		if cancelFresh != nil && cancelFresh.Load() {
			out.noPost = true
			out.err = client.ErrModeNotReady
			fishReadResult(ctx, out, baseAPI, a)
			return out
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
		return out
	})
	return true
}
