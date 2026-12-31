//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	e "github.com/hajimehoshi/ebiten/v2"
	"time"
)

func (g *mmoShell) physicalDown() bool {
	f := &g.fishing
	if !g.controls.mouseDown(e.MouseButtonLeft) {
		f.mouseArmed = false
	} else if g.controls.mouseTap(e.MouseButtonLeft) {
		x, y := g.controls.x, g.controls.y
		f.mouseArmed = mmoFishActionBox.contains(x, y)
	}
	return g.controls.down(e.KeySpace) || g.controls.firstPadDown || f.mouseArmed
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
func (g *mmoShell) mmoFishCloseClick() bool {
	x, y := g.controls.x, g.controls.y
	return g.controls.mouseTap(e.MouseButtonLeft) && mmoFishCloseBox.contains(x, y)
}

func (g *mmoShell) updateMMOFishing(inputReady bool, now time.Time) bool {
	f := &g.fishing
	_, recovering := g.fishingRecovery[g.commandOwner()]
	if !f.open && !recovering {
		if inputReady && g.controls.tap(e.KeyF) && g.fishOpen() {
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
	if !inputReady || !g.controls.focused || g.mmoMovementInputDown() || g.townDirection() != protocol.DirectionStop || g.mmoFishCloseClick() || g.controls.cancel() || g.controls.tap(e.KeyF) {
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
	if g.fishingRetryExpired() && g.pending == nil {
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
	held := g.physicalDown()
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
		if g.controls.tap(e.KeyEnter) || (f.neutral && edge) {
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
		if g.controls.tap(e.KeyDelete) {
			f.confirm = "release"
			f.confirmCast = view.Pending.CastID
			f.confirmState = g.preview.s
			f.confirmRevision = g.loaded.Farm.Revision
			f.message = "Thả cá về nước? Enter xác nhận · Esc hủy"
		} else if f.neutral && (edge || g.controls.tap(e.KeyEnter)) {
			g.fishIntent("claim", view.Pending.CastID, false)
		}
		return true
	}
	if g.controls.tap(e.KeyJ) {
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
