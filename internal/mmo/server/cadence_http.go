package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
)

func isToolActionPath(path string) bool {
	switch path {
	case protocol.RouteFarmActionArm, protocol.RouteFarmActionRelease, protocol.RouteFarmActionStatus, protocol.RouteFarmActionCancel:
		return true
	default:
		return false
	}
}

// NewCadenceTownHTTP is the authenticated M2 development constructor. The
// mandatory impact gate is installed before any workers start or a listener
// is opened. The legacy NewIntegratedHandler remains a separate M1 test path.
func NewCadenceTownHTTP(parent context.Context, repo auth.Repository, clock realtime.ClockSource, opts auth.ServiceOptions, rooms *town.Service) (*TownHTTP, error) {
	return NewCadenceTownHTTPWithNature(parent, repo, clock, opts, rooms, domain.NatureReadiness{})
}

// NewCadenceTownHTTPWithNature accepts only an opaque verified local boot
// capability; the default constructor never enables Nature.
func NewCadenceTownHTTPWithNature(parent context.Context, repo auth.Repository, clock realtime.ClockSource, opts auth.ServiceOptions, rooms *town.Service, nature domain.NatureReadiness) (*TownHTTP, error) {
	var h *TownHTTP
	base, err := newIntegratedHandler(repo, clock, opts, &farmservice.CadenceOptions{
		ImpactGate: func(ctx context.Context, owner, farm, session string, run func() error) error {
			if h == nil {
				return storage.ErrUnavailable
			}
			return h.impactGate(ctx, owner, farm, session, run)
		},
	})
	if err != nil {
		return nil, err
	}
	h, err = NewFarmTownHTTP(parent, base, rooms)
	if err != nil {
		return nil, err
	}
	h.nature = nature
	h.base.nature = nature
	if !h.farmMovement.service.CadenceEnabled() {
		h.Close()
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	if err = h.startFishing(repo, clock); err != nil {
		h.Close()
		return nil, err
	}
	h.startToolWorkers()
	return h, nil
}

// Fixed worker count, no queued ticks: a due scan cannot spawn tasks.
// Start only after the complete authenticated mode edge is initialized.
func (h *TownHTTP) startToolWorkers() {
	const workers = 4
	h.wg.Add(workers)
	for range workers {
		go h.runToolWorker()
	}
}

func (h *TownHTTP) runToolWorker() {
	defer h.wg.Done()
	ticker := time.NewTicker(time.Second / farmservice.MovementTickHz)
	defer ticker.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-ticker.C:
			ctx, stop := context.WithTimeout(h.ctx, 3*time.Second)
			// Legacy recovery remains HTTP status. Negotiated v3 emits
			// bounded receipt events only after the exact gate completes.
			if h.farmMovement.cadenceV31 {
				h.farmMovement.service.RunDueActionsNotifyDelta(ctx, 2, h.captureFarmV31, h.publishFarmV3Completion)
			} else if h.farmMovement.cadenceV3 {
				h.farmMovement.service.RunDueActionsNotify(ctx, 2, h.publishFarmV3Completion)
			} else {
				h.farmMovement.service.RunDueActions(ctx, 2)
			}
			stop()
		}
	}
}

// Called outside the farm lock. Account gate orders impact with logout,
// portal handoff and every admitted command. The core reacquires its own
// lock and rechecks exact lease and pending generation inside run.
func (h *TownHTTP) impactGate(ctx context.Context, owner, farm, session string, run func() error) error {
	if h.ctx.Err() != nil || ctx.Err() != nil || run == nil {
		return storage.ErrUnavailable
	}
	release, acquired := h.accountGates.tryAcquire(owner)
	if !acquired {
		return storage.ErrUnavailable
	}
	defer release()
	if h.fishingActiveHeld(owner, farm) {
		return storage.ErrForbidden
	}
	if present, _ := h.service.Membership(owner, session); present {
		return storage.ErrForbidden
	}
	p := Principal{AccountID: owner, FarmID: farm, SessionID: session}
	if present, _ := h.indoorMembership(p); present {
		return storage.ErrForbidden
	}
	sock := h.farmSocketFor(p)
	if sock == nil || sock.ctx.Err() != nil || sock.p.AccountID != owner || sock.p.FarmID != farm || sock.p.SessionID != session {
		return storage.ErrForbidden
	}
	if err := h.revalidateMutation(ctx, sock.p, sock.token); err != nil {
		switch protocol.ErrorCodeOf(err) {
		case protocol.CodeUnauthenticated:
			return storage.ErrUnauthenticated
		case protocol.CodeForbidden:
			return storage.ErrForbidden
		default:
			return storage.ErrUnavailable
		}
	}
	if sock.ctx.Err() != nil {
		return storage.ErrForbidden
	}
	return run()
}

// The client echo is only a correlation check. Absence or mismatch yields
// a zero lease, which can recover an already committed owner receipt but
// cannot arm, release, or cancel an action for a replacement connection.
func (h *TownHTTP) actionLease(p Principal, r *http.Request) (farmservice.MovementLease, error) {
	var zero farmservice.MovementLease
	values := r.Header.Values(protocol.FarmGenerationHeader)
	if len(values) == 0 {
		return zero, nil
	}
	if len(values) != 1 {
		return zero, protocol.ErrorFor(protocol.CodeInvalidRequest)
	}
	gen, err := strconv.ParseUint(values[0], 10, 64)
	if err != nil || gen == 0 || strconv.FormatUint(gen, 10) != values[0] {
		return zero, protocol.ErrorFor(protocol.CodeInvalidRequest)
	}
	if present, _ := h.indoorMembership(p); present {
		return zero, nil
	}
	if present, _ := h.service.Membership(p.AccountID, p.SessionID); present {
		return zero, nil
	}
	sock := h.farmSocketFor(p)
	if sock == nil || sock.ctx.Err() != nil || sock.p != p || sock.generation != gen {
		return zero, nil
	}
	return sock.lease, nil
}

func (h *TownHTTP) serveToolAction(w http.ResponseWriter, r *http.Request, p Principal) {
	req, err := protocol.DecodeToolAction(r.Body)
	if err != nil {
		writeBackendError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	stopOnShutdown := context.AfterFunc(h.ctx, cancel)
	defer stopOnShutdown()
	token, _ := bearer(r)
	done, err := h.admitFarmHTTP(ctx, p, token, true)
	if err != nil {
		writeBackendError(w, err)
		return
	}
	released := false
	release := func() {
		if !released {
			released = true
			done()
		}
	}
	defer release()
	lease, err := h.actionLease(p, r)
	if err != nil {
		release()
		writeBackendError(w, err)
		return
	}
	if h.fishingActiveHeld(p.AccountID, p.FarmID) {
		lease = farmservice.MovementLease{}
	}
	out, err := h.dispatchToolAction(ctx, p, lease, req, r.URL.Path)

	release() // never hold the account gate while writing to an HTTP peer
	if err != nil {
		if r.URL.Path == protocol.RouteFarmActionArm && out.Ack == nil && out.Receipt == nil && out.ArmRejectedGeneration != 0 {
			if proof := protocol.FarmArmRejectionProof(req, out.ArmRejectedGeneration, protocol.ErrorCodeOf(mapFarmError(err))); proof != "" {
				w.Header().Set(protocol.FarmArmRejectedHeader, proof)
			}
		}
		var cooldown *storage.ActionCooldownError
		if errors.As(err, &cooldown) && cooldown != nil && !cooldown.RetryAt.IsZero() {
			generic := protocol.ErrorFor(protocol.CodeActionCooldown)
			writeJSON(w, http.StatusConflict, protocol.ToolCooldownResponse{Error: protocol.ToolCooldownBody{
				Code: generic.Code, Message: generic.Message, RetryAt: cooldown.RetryAt.UTC(),
			}})
			return
		}
		writeBackendError(w, mapFarmError(err))
		return
	}
	if out.Ack != nil && out.Receipt == nil {
		writeJSON(w, http.StatusOK, out.Ack)
		return
	}
	if out.Ack == nil && out.Receipt != nil && validObject(out.Receipt.Response, protocol.MaxSnapshotBytes) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Receipt.Response)
		return
	}
	writeError(w, protocol.CodeInternal)
}

// Shared dispatch: HTTP and WS use the exact same canonical service entry.
// Account gate, auth and lease admission must already be held by caller.
func (h *TownHTTP) dispatchToolAction(ctx context.Context, p Principal, lease farmservice.MovementLease, req protocol.ToolActionRequest, path string) (farmservice.ActionOutcome, error) {
	s := h.farmMovement.service
	switch path {
	case protocol.RouteFarmActionArm:
		return s.ArmAction(ctx, p.AccountID, p.FarmID, p.SessionID, lease, req)
	case protocol.RouteFarmActionRelease:
		return s.ReleaseAction(ctx, p.AccountID, p.FarmID, p.SessionID, lease, req)
	case protocol.RouteFarmActionStatus:
		return s.StatusAction(ctx, p.AccountID, p.FarmID, p.SessionID, lease, req)
	case protocol.RouteFarmActionCancel:
		return s.CancelAction(ctx, p.AccountID, p.FarmID, p.SessionID, lease, req)
	default:
		return farmservice.ActionOutcome{}, storage.ErrInvalid
	}
}
