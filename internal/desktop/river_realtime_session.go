package desktop

import (
	"errors"
	"runtime"
	"time"

	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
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
	upgradeUnitEconomy bool     // native normal play only; injected QA keeps earlier version
	upgradeLivestock   bool     // native normal play only; injected legacy QA remains V10
	livestockStaged    *r.State // detached V10 catch-up; primary remains untouched
	livestockTarget    time.Time
	clock              realtime.ClockSource
	runner             *realtime.SessionRunner
	migrate            func(*r.State, time.Time) (*r.State, error)
	live               func(*r.State, realtime.Chunk) error
	liveDirty          bool
	adopted            bool // blocks the current frame after a committed owner transition
	visualSecond       float64
	mmoCosmetic        riverMMOCosmeticClock
	view               riverRealtimeViewState
	failure            error
	retryTicks         int // UI retry cadence, never simulation time.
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
	err := g.startRiverRealtime(realtime.SystemClock{}, func(s *r.State, now time.Time) (*r.State, error) {
		return s.StageRealtimeMigration(now, realtime.Vietnam, r.DefaultRealtimeProductionRules())
	}, func(s *r.State, chunk realtime.Chunk) error {
		return s.ApplyRealtimeLive(chunk)
	})
	if err == nil {
		g.realtimeSession.upgradeLivestock = runtime.GOOS != "js"
		g.realtimeSession.upgradeUnitEconomy = runtime.GOOS != "js"
	}
	return err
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
	// The validated candidate owns the canonical fishing binding and its
	// FishingSave slot. Copying its State into the former pointer breaks
	// owner identity and can make the next save fail. Adopt the pointer only
	// after commit, and invalidate every transient gesture and quote.
	g.adoptRealtimeCandidate(candidate)
	return nil
}

// A catch-up may run while a modal, charge, or mouse gesture is active.
// Change the owner atomically before resetting presentation-only state;
// never call a domain action on the abandoned owner or replay a ticket.
func (g *riverGame) adoptRealtimeCandidate(candidate *r.State) {
	mode := g.fishing.mode
	if g.inv.open {
		e.SetRunnableOnUnfocused(g.inv.unfocusedBefore)
	}
	g.s = candidate
	g.realtimeSession.adopted = true
	g.route = candidate.VisitorRoute()
	g.fishing = riverFishingUI{owner: candidate, mode: mode}
	g.inv = riverInventory{}
	g.farmPanel = riverFarmPanel{}
	g.townUI = riverTownUI{}
	g.forge = riverForgePanel{}
	g.townTrade = riverTownTradePanel{}
	g.residentOrders = riverResidentOrdersUI{}
	g.marketPanel = riverMarketPanel{}
	g.kitchenPanel = riverKitchenPanel{}
	g.affinityPanel = riverAffinityPanel{}
	g.gardenBoard = riverGardenBoard{}
	g.journalUI = riverCollectionPanel{}
	g.interiorUI = riverInteriorPanel{}
	g.siloPanel = riverSiloPanel{}
	g.hivePanel = riverHivePanel{}
	g.warehousePanel = riverWarehousePanel{}
	g.forestryBuild = riverForestryBuild{}
	g.hiveBuild = riverHiveBuild{}
	g.penInspect, g.penInspectOn = r.PenRef{}, false
	g.penBuild = riverPenBuildUI{}
	g.buildingReturn = riverBuildingReturn{}
	g.pathReclaim = riverPathReclaim{}
	g.mouseAcquire = riverMouseAcquirePress{}
	g.mouseSleep = riverMouseSleepPress{}
	g.slotMouse = riverSlotPress{}
	g.quickOwner = candidate
	g.emptyRiverHand()
	g.held, g.moving, g.swing = 0, -1, nil
	g.pointer, g.mouseWorld, g.inspectMouse = false, false, false
	g.hoveredHUD, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.cropPicker, g.mapOpen, g.help = false, false, false
	g.cancelQueuedFarmJPEG()
	g.velocity = world.Vec{}
	g.detour.Reset()
	g.follow = riverFollow{}
	g.miningFeel = riverMiningFeel{}
	g.treeFX = riverTreeFX{}
	g.timedFeel = timedWorkshopFeel{}
	g.originalFX = riverOriginalFX{}
	g.footBrush = riverFootTrail{}
	g.animalHeadings = riverAnimalHeadings{}
	g.effects = nil
	g.motionGate, g.motionCloseGate = riverMotionGate{}, riverMotionGate{}
}

// Upgrade only after legacy V10 production catches up. Each frame stages
// at most 720 logical minutes on a detached snapshot. No intermediate V10
// primary is written: the final V11/V12 CAS archives the original observed raw
// primary and advances the token once. A failed writer leaves the live
// source untouched, retaining only a disposable candidate for retry.
func (g *riverGame) stepLivestockUpgrade(write riverSaveWriter) bool {
	rt := &g.realtimeSession
	now := rt.clock.Now()
	if rt.livestockStaged == nil {
		if g.s.Realtime == nil {
			staged, err := rt.migrate(g.s, now)
			if err != nil {
				return g.realtimeFailure(err)
			}
			rt.livestockStaged = staged
		} else {
			rt.livestockStaged = g.s
		}
		rt.livestockTarget = now
	}
	// Rollback during catch-up truncates the pinned observation. The already
	// settled high-water is retained, never replayed or used to age livestock.
	if now.Before(rt.livestockTarget) {
		rt.livestockTarget = now
	}
	staged := rt.livestockStaged
	chunk, err := staged.Realtime.Plan(rt.livestockTarget, 720)
	if err != nil {
		return g.realtimeFailure(err)
	}
	if chunk.After != chunk.Before {
		staged, err = staged.StageRealtimeChunk(chunk)
		if err != nil {
			return g.realtimeFailure(err)
		}
		rt.livestockStaged = staged
	}
	rt.view.AppliedUnix = staged.Realtime.AppliedUnix
	rt.view.ClockBackwards = chunk.ClockBackwards
	rt.view.RemainingMinutes = chunk.RemainingMinutes
	rt.view.Syncing = true
	if chunk.RemainingMinutes > 0 {
		return true
	}
	candidate := staged
	if candidate.Version < r.LivestockSaveVersion {
		candidate, err = candidate.StageLivestockMigration()
		if err != nil {
			return g.realtimeFailure(err)
		}
	}
	if rt.upgradeUnitEconomy && candidate.Version < r.UnitEconomySaveVersion {
		candidate, err = candidate.StageUnitEconomyMigration()
		if err != nil {
			return g.realtimeFailure(err)
		}
	}
	if err = g.installRealtimeCandidate(candidate, write); err != nil {
		return g.realtimeFailure(err)
	}
	rt.livestockStaged = nil
	rt.livestockTarget = time.Time{}
	rt.runner.Reset()
	rt.view.Syncing = false
	rt.view.ErrorText = ""
	rt.failure = nil
	rt.visualSecond = float64(candidate.Realtime.AppliedUnix % 60)
	return true // never accept gameplay input on the same owner-transition frame
}

// stepRiverRealtime runs before every early-return/input branch in Update.
// Returns true while a catch-up or a failed save needs to block gameplay;
// no command may interleave with an unsettled observation.
func (g *riverGame) stepRiverRealtime(write riverSaveWriter) bool {
	rt := &g.realtimeSession
	rt.adopted = false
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
	if rt.upgradeUnitEconomy && g.s.Version < r.UnitEconomySaveVersion || rt.upgradeLivestock && g.s.Version < r.LivestockSaveVersion {
		return g.stepLivestockUpgrade(write)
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
