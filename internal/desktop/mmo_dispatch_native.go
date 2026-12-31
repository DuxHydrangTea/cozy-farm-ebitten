//go:build !js

package desktop

import (
	"context"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// Each worker hands off exactly one completion. Only Update may apply it.
// A canceled worker transfers ownership to the drain instead.
type mmoResult interface {
	applyMMO(*mmoShell, mmoViewWitness) mmoObservation
}

type mmoPending struct {
	backgroundView bool
	cancel         context.CancelFunc
	done           chan mmoResult
}

type mmoViewWitness struct {
	now   time.Time
	scope client.FarmViewScope
	pose  client.FarmPose
	live  bool
}

func (g *mmoShell) poll() {
	p := g.pending
	if p == nil {
		return
	}
	// Preemption has already run. Keep the original worker and buffered
	// completion during the gap before a Stop keepalive acknowledgement.
	var view mmoViewWitness
	if p.backgroundView {
		view.now = time.Now()
		view.scope, view.pose, view.live = g.quietFarmViewWitness(view.now, false)
		if !view.live && g.canWaitFarmViewACK(view.now) {
			return
		}
	}
	select {
	case result := <-p.done:
		p.cancel()
		g.pending = nil // handlers may immediately start the next worker
		observed := result.applyMMO(g, view)
		g.recoveryObserve(observed)
	default:
	}
}

func (g *mmoShell) cancel() {
	if p := g.pending; p != nil {
		g.tracker.interrupt(g.commandOwner())
		p.cancel()
		g.pending = nil
		go func() {
			if v, ok := (<-p.done).(interface{ discardMMO() }); ok {
				v.discardMMO()
			}
		}()
	}
	g.password = ""
}

func (v *mmoFishingResult) discardMMO() {
	if v.handle != nil {
		_ = v.closeReturnedHandle()
	}
}
func (v *mmoIndoorResult) discardMMO() { v.close() }
func (v mmoMovementResult) discardMMO() {
	if v.movement != nil {
		v.movement.Close()
	}
}
func (v *mmoTownResult) discardMMO() {
	if v.conn != nil {
		v.conn.Close()
	}
	if v.farm != nil {
		v.farm.Close()
	}
}

// Recovery needs only the post-handler failure and which invariant to
// validate. It never receives the credentials or socket returned by a worker.
type mmoObservation struct {
	check mmoRecoveryCheck
	err   error
}
type mmoRecoveryCheck uint8

const (
	checkWorkerError mmoRecoveryCheck = iota
	checkSnapshot
	checkMovement
	checkMode
	checkFarmView
	checkScopedRead
	skipRecovery
)

type mmoSnapshotResult struct {
	auth   client.Auth
	loaded client.Loaded
	state  *r.State
	err    error
	source mmoReadSource
}

type mmoReadSource uint8

const (
	readSession mmoReadSource = iota
	readCadence
	readMovement
)

type mmoLogoutResult struct{ err error }
type mmoMovementResult struct {
	movement *client.FarmSocket
	err      error
}
type mmoCommandResult struct {
	owner   mmoCommandOwner
	command *client.CommandOutcome
	request *protocol.CommandRequest
	state   *r.State
}
type mmoMapRead struct {
	mmoSnapshotResult
	mapRead *mmoFarmMapScope
}
type mmoJournalRead struct {
	mmoSnapshotResult
	journalRead *mmoJournalScope
}
type mmoMarketRead struct {
	mmoSnapshotResult
	marketRead *mmoMarketScope
}

func (v mmoSnapshotResult) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	switch v.source {
	case readCadence:
		g.commands.busy = false
	case readMovement:
		g.movement.reading = false
	}
	g.finishSnapshotRead(v)
	return mmoObservation{checkSnapshot, v.err}
}
func (v mmoLogoutResult) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	if v.err != nil {
		g.notice = "Đã đăng xuất trên máy; server chưa xác nhận hủy phiên."
	} else {
		g.notice = "Đã đăng xuất."
	}
	return mmoObservation{skipRecovery, nil}
}
func (v mmoMovementResult) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	g.finishFarmMovement(v)
	return mmoObservation{checkMovement, v.err}
}
func (v mmoCommandResult) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	// A late result must not change credentials, the UI or recovery counters.
	if v.owner != g.commandOwner() || v.command == nil || v.request == nil || !g.tracker.pending(v.owner).accepts(*v.request) {
		return mmoObservation{check: skipRecovery}
	}
	g.finishFarmCommand(v)
	return mmoObservation{checkWorkerError, commandReadError(v.command, nil)}
}
func commandReadError(o *client.CommandOutcome, fallback error) error {
	if o != nil {
		if o.ReadErr != nil {
			return o.ReadErr
		}
		if o.RetrySame {
			return o.CommandErr
		}
	}
	return fallback
}
func (v mmoMapRead) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	g.finishFarmMapRead(v, time.Now())
	return mmoObservation{checkScopedRead, v.err}
}
func (v mmoJournalRead) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	g.finishJournalRead(v)
	return mmoObservation{checkScopedRead, v.err}
}
func (v mmoMarketRead) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	g.finishMarketRead(v)
	return mmoObservation{checkScopedRead, v.err}
}
func (v *mmoFarmViewResult) applyMMO(g *mmoShell, w mmoViewWitness) mmoObservation {
	if !w.now.IsZero() {
		g.finishMMOFarmViewWitness(v, w.now, w.scope, w.pose, w.live)
	} else {
		g.finishMMOFarmView(v, time.Now())
	}
	return mmoObservation{checkFarmView, v.err}
}
func (v *mmoTownResult) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	g.finishTown(v)
	return mmoObservation{checkMode, v.err}
}
func (v *mmoIndoorResult) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	g.finishMMOIndoor(v)
	return mmoObservation{checkMode, commandReadError(v.furniture, v.err)}
}
func (v *mmoFishingResult) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	g.finishFishing(v)
	if v.readErr != nil {
		return mmoObservation{checkWorkerError, v.readErr}
	}
	return mmoObservation{checkWorkerError, v.err}
}
func (v *mmoCadenceResult) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	g.finishCadence(v)
	return mmoObservation{checkWorkerError, v.err}
}
func (g *mmoShell) start(work func(context.Context) mmoResult) {
	if g.pending != nil {
		return
	}
	g.clearMMOFarmView()
	g.notice = ""
	g.startPending(work)
}
func (g *mmoNetwork) startPending(work func(context.Context) mmoResult) {
	if g.pending != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &mmoPending{cancel: cancel, done: make(chan mmoResult, 1)}
	g.pending = p
	go func() { p.done <- work(ctx) }()
}
