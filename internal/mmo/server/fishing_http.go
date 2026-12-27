package server

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"net/http"
	"strconv"
	"sync"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	fs "cozyfarm.local/golang/internal/mmo/fishingservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

type fishingHTTP struct {
	controller *fs.Controller
	repo       storage.FarmRepository
	rate       *boundedTownRate
	mu         sync.Mutex
	slots      map[string]fishingSlot
}
type fishingSlot struct {
	handle   fs.Handle
	farm     *farmSocket
	town     *townSocket
	revision int64
	terminal *fs.Step
	expires  time.Time
}
type fishingMeta struct {
	p                Principal
	token, path      string
	farmGen, townGen uint64
	consumeCastID    uint64 // validated claim/release, used only after a new commit
}
type fishingMetaKey struct{}

func fishingIdentity(p Principal) fs.Identity {
	return fs.Identity{Owner: p.AccountID, Farm: p.FarmID, Session: p.SessionID}
}
func isFishingPath(p string) bool {
	switch p {
	case protocol.RouteFishingAction, protocol.RouteFishingStart, protocol.RouteFishingInput, protocol.RouteFishingStatus, protocol.RouteFishingClose:
		return true
	}
	return false
}
func (h *TownHTTP) startFishing(repo storage.FarmRepository, clock realtime.ClockSource) error {
	f := &fishingHTTP{repo: repo, rate: newTownRate(8192, 30, 60), slots: make(map[string]fishingSlot)}
	c, e := fs.New(repo, clock, h.fishingGate)
	if e != nil {
		return e
	}
	f.controller = c
	h.fishing = f
	h.indoorEntryBlocked = h.fishingActiveHeld
	const workers = 4
	h.wg.Add(workers)
	for i := 0; i < workers; i++ {
		go h.runFishingWorker(i, workers)
	}
	return nil
}
func (f *fishingHTTP) get(farm string) fishingSlot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.slots[farm]
}
func (f *fishingHTTP) set(v fishingSlot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	for key, slot := range f.slots {
		if slot.terminal != nil && !now.Before(slot.expires) {
			delete(f.slots, key)
		}
	}
	if len(f.slots) >= fs.MaxActive*2 {
		for key, slot := range f.slots {
			if slot.terminal != nil {
				delete(f.slots, key)
				break
			}
		}
	}
	if len(f.slots) < fs.MaxActive*2 || f.slots[v.handle.Identity.Farm].handle.Generation != 0 {
		f.slots[v.handle.Identity.Farm] = v
	}
}
func (f *fishingHTTP) drop(h fs.Handle) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.slots[h.Identity.Farm].handle == h {
		delete(f.slots, h.Identity.Farm)
	}
}

// clearConsumedTerminal is cache cleanup, not entitlement. Only a successful
// new claim/release Publish invokes it; a replay cannot clear a newer cast.
func (f *fishingHTTP) clearConsumedTerminal(owner, farm string, cast uint64, revision int64) {
	if cast == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.slots[farm]
	if v.handle.Identity.Owner == owner && v.terminal != nil && v.terminal.Landed != nil && v.terminal.Receipt != nil && v.terminal.Landed.CastID == cast && v.terminal.Receipt.Revision < revision {
		delete(f.slots, farm)
	}
}
func (h *TownHTTP) cancelFishingHeld(owner, farm string) {
	if h.fishing == nil {
		return
	}
	f := h.fishing
	v := f.get(farm)
	f.controller.CancelFarmHeld(owner, farm)
	if v.handle.Identity.Owner == owner {
		f.drop(v.handle)
	}
}
func (h *TownHTTP) cancelFishingSocketHeld(owner, session string, farm *farmSocket, town *townSocket) {
	if h.fishing == nil {
		return
	}
	f := h.fishing
	f.mu.Lock()
	var v fishingSlot
	for _, slot := range f.slots {
		if slot.handle.Identity.Owner == owner && slot.handle.Identity.Session == session && ((farm != nil && slot.farm == farm) || (town != nil && slot.town == town)) {
			v = slot
			break
		}
	}
	f.mu.Unlock()
	if v.handle.Generation != 0 {
		f.controller.CancelHeld(v.handle)
		f.drop(v.handle)
	}
}
func (h *TownHTTP) cancelFishingSessionHeld(owner, session string) {
	if h.fishing == nil {
		return
	}
	f := h.fishing
	f.mu.Lock()
	var v fishingSlot
	for _, slot := range f.slots {
		if slot.handle.Identity.Owner == owner && slot.handle.Identity.Session == session {
			v = slot
			break
		}
	}
	f.mu.Unlock()
	if v.handle.Generation != 0 {
		f.controller.CancelHeld(v.handle)
		f.drop(v.handle)
	}
}
func (h *TownHTTP) fishingActiveHeld(owner, farm string) bool {
	return h.fishing != nil && h.fishing.controller.ActiveHeld(owner, farm).Generation != 0
}

// One fixed worker per stable shard; no spawned jobs/queued ticks. A slow
// landing stalls only its shard; other farms cannot earn catch-up steps.
func (h *TownHTTP) runFishingWorker(shard, workers int) {
	defer h.wg.Done()
	t := time.NewTicker(time.Second / 60)
	defer t.Stop()
	f := h.fishing
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			for _, handle := range f.controller.Active() {
				hash := fnv.New32a()
				_, _ = hash.Write([]byte(handle.Identity.Farm))
				if int(hash.Sum32()%uint32(workers)) != shard {
					continue
				}
				ctx, stop := context.WithTimeout(h.ctx, 3*time.Second)
				step, _ := f.controller.Tick(ctx, handle)
				stop()
				// Terminal status is installed synchronously by OnLand in
				// the account gate. Remove only a vanished attempt on error;
				// a busy gate leaves the still-live handle for a later tick.
				if step.Landed == nil && f.controller.ActiveHeld(handle.Identity.Owner, handle.Identity.Farm) != handle {
					f.drop(handle)
				}

			}
		}
	}
}

func (h *TownHTTP) fishingGate(ctx context.Context, id fs.Identity, run func(fs.Admission) error) error {
	if h.ctx.Err() != nil || ctx.Err() != nil {
		return storage.ErrUnavailable
	}
	release, acquired := h.accountGates.tryAcquire(id.Owner)
	if !acquired {
		return storage.ErrUnavailable
	}
	defer release()
	f := h.fishing
	meta, external := ctx.Value(fishingMetaKey{}).(fishingMeta)
	slot := f.get(id.Farm)
	p := Principal{AccountID: id.Owner, FarmID: id.Farm, SessionID: id.Session}
	if external {
		if fishingIdentity(meta.p) != id {
			return storage.ErrForbidden
		}
		p = meta.p
		if e := h.revalidateMutation(ctx, p, meta.token); e != nil {
			return e
		}
	}
	var farm *farmSocket
	var ts *townSocket
	var lease *farmservice.MovementLease
	var auth fs.Authority
	admitErr := error(storage.ErrForbidden)
	var townRev int64 = -1
	present, same := h.service.Membership(id.Owner, id.Session)
	indoorPresent, _ := h.indoorMembership(p)
	if !indoorPresent && present && same {
		h.mu.Lock()
		candidate := h.sockets[id.Owner]
		h.mu.Unlock()
		if candidate != nil && candidate.ctx.Err() == nil && candidate.sessionID == id.Session && candidate.p.FarmID == id.Farm && candidate.p.AccountID == id.Owner && ((external && meta.token == candidate.token && meta.townGen == candidate.lease.Generation() && meta.farmGen == 0) || (!external && slot.handle.Identity == id && slot.town == candidate)) {
			ts = candidate
			pos, face, e := h.service.FishingPose(ts.lease)
			if e == nil {
				auth = fs.Authority{Town: true, Generation: ts.lease.Generation(), Position: pos, Facing: face}
				if external && (meta.path == protocol.RouteFishingStart || meta.path == protocol.RouteFishingAction) {
					snap, e := f.repo.GetFarm(ctx, id.Owner, id.Farm)
					if e == nil && snap.OwnerID == id.Owner && snap.FarmID == id.Farm {
						townRev = snap.Revision
					}
				} else if slot.handle.Identity == id && slot.town == ts {
					townRev = slot.revision
				}
				if townRev >= 0 {
					auth.Revision = townRev
					admitErr = nil
				}
			}
		}
	} else if !indoorPresent && !present {
		candidate := h.farmSocketFor(p)
		if candidate != nil && candidate.ctx.Err() == nil && candidate.p.AccountID == id.Owner && candidate.p.FarmID == id.Farm && candidate.p.SessionID == id.Session && ((external && meta.token == candidate.token && meta.farmGen == candidate.generation && meta.townGen == 0) || (!external && slot.handle.Identity == id && slot.farm == candidate)) {
			farm = candidate
			lease = &farm.lease
		}
	}
	return h.farmMovement.service.WithFishingMovement(id.Owner, id.Farm, id.Session, lease, func(m farmservice.FishingMovementAccess) error {
		if ts != nil && !m.NoActor {
			admitErr = storage.ErrForbidden
		}
		if farm != nil && m.Pose != nil {
			v := m.Pose
			auth = fs.Authority{Generation: v.Generation, Revision: v.Revision, Position: world.Vec{X: v.X, Y: v.Y}, Facing: v.Facing, Moving: v.Moving}
			admitErr = nil
		}
		// Gate has captured exact server pose. For new start/action, mode failures
		// are returned inside storage callback; owner receipt recovery still works.
		if external && meta.path != protocol.RouteFishingAction && meta.path != protocol.RouteFishingStart && (admitErr != nil || slot.handle.Identity != id || slot.farm != farm || slot.town != ts) {
			return storage.ErrForbidden
		}
		publishedRev := auth.Revision
		g := fs.Admission{Admit: func() (fs.Authority, error) { return auth, admitErr }, Publish: func(s storage.Snapshot) {
			m.Publish(s)
			publishedRev = s.Revision
			if external && meta.path == protocol.RouteFishingAction && meta.consumeCastID != 0 {
				f.clearConsumedTerminal(id.Owner, id.Farm, meta.consumeCastID, s.Revision)
			}
		}, Invalidate: func() { m.Invalidate() }, BeforeLand: func() error {
			var sockP Principal
			var token string
			if farm != nil && farm.ctx.Err() == nil {
				sockP, token = farm.p, farm.token
			} else if ts != nil && ts.ctx.Err() == nil {
				sockP, token = ts.p, ts.token
			} else {
				return storage.ErrUnauthenticated
			}
			if e := h.revalidateMutation(ctx, sockP, token); e != nil {
				return e
			}
			if farm != nil && (farm.ctx.Err() != nil || !m.StillValid()) || ts != nil && ts.ctx.Err() != nil {
				return storage.ErrUnauthenticated
			}
			if ts != nil {
				pos, face, e := h.service.FishingPose(ts.lease)
				if e != nil || pos != auth.Position || face != auth.Facing {
					return storage.ErrForbidden
				}
			}
			return nil
		}, OnLand: func(step fs.Step) {
			// Only exact post-commit terminal metadata; no private snapshot.
			f.mu.Lock()
			defer f.mu.Unlock()
			cur := f.slots[id.Farm]
			if cur.handle == slot.handle && cur.handle.Generation != 0 {
				cur.terminal = &step
				cur.expires = time.Now().Add(time.Minute)
				cur.revision = step.Receipt.Revision
				f.slots[id.Farm] = cur
			}
		}}
		err := run(g)
		// Install active routing witness before releasing gate, so worker cannot see
		// an activated attempt without exact socket/revision binding.
		active := f.controller.ActiveHeld(id.Owner, id.Farm)
		if active.Generation != 0 && active.Identity == id && admitErr == nil {
			if slot.handle != active {
				f.set(fishingSlot{handle: active, farm: farm, town: ts, revision: publishedRev})
			} else if publishedRev != slot.revision {
				slot.revision = publishedRev
				f.set(slot)
			}
		} else if active.Generation == 0 && err != nil && slot.terminal == nil && slot.handle.Generation != 0 {
			f.drop(slot.handle)
		}
		return err
	})
}
func parseFishingGen(r *http.Request, name string) (uint64, error) {
	v := r.Header.Values(name)
	if len(v) == 0 {
		return 0, nil
	}
	if len(v) != 1 {
		return 0, protocol.ErrorFor(protocol.CodeInvalidRequest)
	}
	g, e := strconv.ParseUint(v[0], 10, 64)
	if e != nil || g == 0 || strconv.FormatUint(g, 10) != v[0] {
		return 0, protocol.ErrorFor(protocol.CodeInvalidRequest)
	}
	return g, nil
}
func fishingErr(e error) error {
	if e == nil {
		return nil
	}
	if errors.Is(e, domain.ErrFishingLease) || errors.Is(e, storage.ErrConflict) {
		return protocol.ErrorFor(protocol.CodeActionBusy)
	}
	if protocol.ErrorCodeOf(e) != protocol.CodeInternal {
		return e
	}
	return mapFarmError(e)
}
func fishingHandle(id fs.Identity, req string, g uint64) fs.Handle {
	return fs.Handle{Identity: id, Generation: g, StartRequestID: req}
}

type fishingAck struct {
	Receipt json.RawMessage                `json:"receipt"`
	Handle  *protocol.FishingHandleRequest `json:"handle,omitempty"`
}
type fishingStatus struct {
	Phase   string                 `json:"phase"`
	View    *protocol.FishingView  `json:"view,omitempty"`
	Catch   *protocol.FishingCatch `json:"catch,omitempty"`
	Receipt json.RawMessage        `json:"receipt,omitempty"`
}

func (h *TownHTTP) serveFishing(w http.ResponseWriter, req *http.Request, p Principal) {
	f := h.fishing
	if f == nil {
		writeError(w, protocol.CodeUnavailable)
		return
	}
	if !f.rate.allow(p.AccountID, time.Now()) {
		writeError(w, protocol.CodeRateLimited)
		return
	}
	fg, e := parseFishingGen(req, protocol.FarmGenerationHeader)
	if e != nil {
		writeBackendError(w, e)
		return
	}
	tg, e := parseFishingGen(req, protocol.TownGenerationHeader)
	if e != nil || fg != 0 && tg != 0 {
		writeError(w, protocol.CodeInvalidRequest)
		return
	}
	token, _ := bearer(req)
	ctx, stop := context.WithTimeout(req.Context(), requestTimeout)
	defer stop()
	meta := fishingMeta{p: p, token: token, path: req.URL.Path, farmGen: fg, townGen: tg}
	ctx = context.WithValue(ctx, fishingMetaKey{}, meta)
	id := fishingIdentity(p)
	switch req.URL.Path {
	case protocol.RouteFishingAction:
		v, e := protocol.DecodeFishingAction(req.Body)
		if e != nil {
			writeBackendError(w, e)
			return
		}
		a := domain.FishingIntroduce
		if v.Action == "claim" {
			a = domain.FishingClaim
		} else if v.Action == "release" {
			a = domain.FishingRelease
		}
		if a == domain.FishingClaim || a == domain.FishingRelease {
			meta.consumeCastID = v.CastID
			ctx = context.WithValue(ctx, fishingMetaKey{}, meta)
		}
		receipt, e := f.controller.Action(ctx, id, v.RequestID, v.ExpectedRevision, domain.FishingIntent{Action: a, CastID: v.CastID, Confirm: v.Confirm})
		if e != nil {
			writeBackendError(w, fishingErr(e))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(receipt.Response)
	case protocol.RouteFishingStart:
		v, e := protocol.DecodeFishingStart(req.Body)
		if e != nil {
			writeBackendError(w, e)
			return
		}
		mode := r.FishingStandard
		if v.Mode == "easy" {
			mode = r.FishingEasy
		}
		res, e := f.controller.Start(ctx, id, v.RequestID, v.ExpectedRevision, mode)
		if e != nil {
			writeBackendError(w, fishingErr(e))
			return
		}
		out := fishingAck{Receipt: res.Receipt.Response}
		if res.Handle.Generation != 0 {
			out.Handle = &protocol.FishingHandleRequest{StartRequestID: res.Handle.StartRequestID, Generation: res.Handle.Generation}
		}
		writeJSON(w, http.StatusOK, out)
	case protocol.RouteFishingInput:
		v, e := protocol.DecodeFishingInput(req.Body)
		if e != nil {
			writeBackendError(w, e)
			return
		}
		ok, e := f.controller.Input(ctx, fishingHandle(id, v.StartRequestID, v.Generation), v.Seq, v.Down)
		if e != nil {
			writeBackendError(w, fishingErr(e))
			return
		}
		writeJSON(w, http.StatusOK, struct {
			Accepted bool `json:"accepted"`
		}{ok})
	case protocol.RouteFishingStatus, protocol.RouteFishingClose:
		v, e := protocol.DecodeFishingHandle(req.Body)
		if e != nil {
			writeBackendError(w, e)
			return
		}
		handle := fishingHandle(id, v.StartRequestID, v.Generation)
		var out fishingStatus
		e = h.fishingGate(ctx, id, func(g fs.Admission) error {
			if _, e := g.Admit(); e != nil {
				return e
			}
			slot := f.get(id.Farm)
			if slot.handle != handle {
				return domain.ErrFishingLease
			}
			if req.URL.Path == protocol.RouteFishingClose {
				if slot.terminal == nil && !f.controller.CancelHeld(handle) {
					return domain.ErrFishingLease
				}
				f.drop(handle)
				out.Phase = "closed"
				return nil
			}
			if slot.terminal != nil && time.Now().Before(slot.expires) {
				out = fishingStatus{Phase: "landed", Catch: publicFishingCatch(slot.terminal.Landed), Receipt: slot.terminal.Receipt.Response}
				return nil
			}
			v, e := f.controller.StatusHeld(handle, g)
			if e != nil {
				return e
			}
			out = fishingStatus{Phase: "active", View: publicFishingView(v)}
			return nil
		})
		if e != nil {
			writeBackendError(w, fishingErr(e))
			return
		}
		writeJSON(w, http.StatusOK, out)
	default:
		writeError(w, protocol.CodeInvalidRequest)
	}
}

func publicFishingView(v r.FishingView) *protocol.FishingView {
	return &protocol.FishingView{Phase: uint8(v.Phase), Spot: v.Spot, Tick: v.Tick, Deadline: v.Deadline, ReelRound: v.ReelRound, ReelHits: v.ReelHits, ReelTargetStart: v.ReelTargetStart, ReelTargetEnd: v.ReelTargetEnd}
}
func publicFishingCatch(v *r.FishingCatch) *protocol.FishingCatch {
	if v == nil {
		return nil
	}
	return &protocol.FishingCatch{CastID: v.CastID, Spot: v.Spot, Species: v.Species, Quantity: v.Quantity}
}
