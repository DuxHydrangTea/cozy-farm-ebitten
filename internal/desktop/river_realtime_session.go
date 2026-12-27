package desktop

import (
	"errors"
	"time"

	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

// Only view data is exposed to presentation. The renderer never observes the
// system clock, plans a chunk, or edits durable progress.
type riverRealtimeViewState struct {
	Active, Syncing, ClockBackwards bool
	RemainingMinutes                int
	AppliedUnix                     int64
	ErrorText                       string
}

type riverRealtimeSession struct {
	clock        realtime.ClockSource
	runner       *realtime.SessionRunner
	migrate      func(*r.State, time.Time) (*r.State, error)
	live         func(*r.State, realtime.Chunk) error
	liveDirty    bool
	visualSecond float64
	view         riverRealtimeViewState
	failure      error
	retryTicks   int // UI retry cadence, never simulation time.
}

func (g *riverGame) realtimeView() riverRealtimeViewState { return g.realtimeSession.view }

// realtimeVisualSecond is a frame-cached presentation sample. Draw callers
// must never read wall time or advance the world. UTC fixed-offset zones have
// the same seconds-within-minute. In a catch-up or rollback this stays at the
// settled cursor rather than showing future uncommitted activity.
func (g *riverGame) realtimeVisualSecond() (bool, float64) {
	return g.realtimeSession.runner != nil && g.s != nil && g.s.Realtime != nil, g.realtimeSession.visualSecond
}

// The integration branch enables the provisional QA rules only in a normal
// play session. The released main branch remains legacy until approved.
func (g *riverGame) configureRiverRealtime() error {
	return g.startRiverRealtime(realtime.SystemClock{}, func(s *r.State, now time.Time) (*r.State, error) {
		return s.StageRealtimeMigration(now, realtime.Vietnam, r.DefaultRealtimeProductionRules())
	}, func(s *r.State, chunk realtime.Chunk) error {
		return s.ApplyRealtimeLive(chunk)
	})
}

// Start only for actual play sessions. Existing fixture/probe sessions retain
// the legacy clock until they explicitly install an injected realtime clock.
func (g *riverGame) startRiverRealtime(clock realtime.ClockSource, migrate func(*r.State, time.Time) (*r.State, error), live func(*r.State, realtime.Chunk) error) error {
	if migrate == nil || live == nil {
		return realtime.ErrInvalidClock
	}
	runner, err := realtime.NewSessionRunner(clock, 720)
	if err != nil {
		return err
	}
	g.realtimeSession = riverRealtimeSession{clock: clock, runner: runner, migrate: migrate, live: live, view: riverRealtimeViewState{Active: true}}
	return nil
}

func (g *riverGame) realtimeFailure(err error) bool {
	rt := &g.realtimeSession
	rt.failure = err
	rt.view.Syncing = true
	rt.view.ErrorText = classifyRiverSaveExit(err).toast()
	rt.retryTicks = 60
	if errors.Is(err, save.ErrRiverSaveConflict) || errors.Is(err, realtime.ErrSessionChanged) {
		g.saveConflict = true
		rt.view.ErrorText = riverSaveExitConflict.toast()
	}
	return true
}

// stage and validate a detached candidate; the original State remains the
// live owner until the observed-slot transaction succeeds. A demo session
// is explicitly volatile and never writes a real save.
func (g *riverGame) installRealtimeCandidate(candidate *r.State, write riverSaveWriter) error {
	if candidate == nil || candidate.Realtime == nil {
		return realtime.ErrInvalidClock
	}
	if err := candidate.Realtime.ValidateStateMinute(candidate.Minutes); err != nil {
		return err
	}
	if g.path != "" {
		if write == nil {
			return save.ErrProtected
		}
		if err := write(g.path, candidate); err != nil {
			return err
		}
	}
	// Preserve State ownership identity (UI input and camera refer to this
	// pointer). The staged domain must preserve or invalidate its own tickets.
	*g.s = *candidate
	return nil
}

// stepRiverRealtime runs before every early-return/input branch in Update.
// Returns true while a catch-up or a failed save needs to block gameplay;
// no command may interleave with an unsettled observation.
func (g *riverGame) stepRiverRealtime(write riverSaveWriter) bool {
	rt := &g.realtimeSession
	if rt.runner == nil || g.s == nil {
		return false
	}
	if g.saveConflict {
		rt.view.Syncing = true
		rt.view.ErrorText = riverSaveExitConflict.toast()
		return true
	}
	if rt.retryTicks > 0 {
		rt.retryTicks--
		return true
	}
	if g.s.Realtime == nil {
		candidate, err := rt.migrate(g.s, rt.clock.Now())
		if err != nil {
			return g.realtimeFailure(err)
		}
		if err = g.installRealtimeCandidate(candidate, write); err != nil {
			return g.realtimeFailure(err)
		}
		rt.runner.Reset()
	}
	// A live minute applied in RAM must not be applied again if its subsequent
	// durable save failed. Retry the same complete coherent state first.
	if rt.liveDirty {
		if g.path != "" {
			if write == nil {
				return g.realtimeFailure(save.ErrProtected)
			}
			if err := write(g.path, g.s); err != nil {
				return g.realtimeFailure(err)
			}
		}
		rt.liveDirty = false
	}
	oldMinute, paid := g.s.Minutes, g.s.Economy.LastPaidDay
	wasSyncing := rt.view.Syncing && rt.view.RemainingMinutes > 0
	p, err := rt.runner.Step(*g.s.Realtime, func(chunk realtime.Chunk) error {
		// No offline backlog: apply on the existing live State so a fishing
		// minigame or transient action does not lose its owner every second.
		if !wasSyncing && chunk.RemainingMinutes == 0 && chunk.Minutes <= 1 {
			if err := rt.live(g.s, chunk); err != nil {
				return err
			}
			rt.liveDirty = chunk.Minutes > 0 && g.path != ""
			return nil
		}
		candidate, err := g.s.StageRealtimeChunk(chunk)
		if err != nil {
			return err
		}
		return g.installRealtimeCandidate(candidate, write)
	})
	rt.view.AppliedUnix = p.AppliedUnix
	rt.view.ClockBackwards = p.ClockBackwards
	rt.view.RemainingMinutes = p.RemainingMinutes
	rt.view.Syncing = p.RemainingMinutes > 0
	rt.visualSecond = float64(p.AppliedUnix % 60)
	if !rt.view.Syncing && !rt.view.ClockBackwards && err == nil {
		now := rt.clock.Now()
		if now.Unix() == p.AppliedUnix {
			rt.visualSecond += float64(now.Nanosecond()) / float64(time.Second)
		}
	}
	if err != nil {
		return g.realtimeFailure(err)
	}
	if rt.liveDirty {
		if write == nil {
			return g.realtimeFailure(save.ErrProtected)
		}
		if err := write(g.path, g.s); err != nil {
			return g.realtimeFailure(err)
		}
		rt.liveDirty = false
	}
	rt.view.ErrorText = ""
	rt.failure = nil
	if g.s.Minutes != oldMinute {
		g.revalidateRiverBuildingReturnAfterTime()
		g.farmPaymentNotice(paid)
	}
	if rt.view.Syncing {
		return true
	}
	// All production clocks have been reconciled to this coherent observation.
	// In particular, never stamp a newly placed object with raw time ahead of
	// a still-running catch-up or behind the high-water cursor after a rollback.
	g.s.ObserveRealtimeUnix(g.s.Realtime.AppliedUnix)
	return false
}
