//go:build !js

package desktop

import (
	"time"

	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Presentation-only modal: opening, closing and declining never retire a
// session or alter a retained command. Only the explicit confirmation emits
// the logout action. The neutral latch also consumes the final release frame.
type mmoSystemMenu struct {
	open, confirm, neutral bool
	focus, pressed         int
}
type mmoSystemInput struct {
	ready, quiet, escape, choose, activate, press, release, down bool
	hit                                                          int
}
type mmoSystemAction uint8

const (
	mmoSystemNone mmoSystemAction = iota
	mmoSystemLogout
)
const (
	mmoSystemStay  = 1
	mmoSystemLeave = 2
)

var mmoSystemStayBox = box{380, 388, 250, 54}
var mmoSystemLeaveBox = box{650, 388, 250, 54}

func (m *mmoSystemMenu) blocks() bool { return m.open || m.neutral }
func (m *mmoSystemMenu) begin(confirm bool) {
	*m = mmoSystemMenu{open: true, confirm: confirm, neutral: true, focus: mmoSystemStay}
}
func (m *mmoSystemMenu) close() {
	*m = mmoSystemMenu{neutral: true}
}
func (m *mmoSystemMenu) step(in mmoSystemInput, canLogout bool) mmoSystemAction {
	if !in.ready {
		// A focus or recovery interruption retires the destructive selection.
		if m.open {
			m.focus = mmoSystemStay
		}
		m.pressed = 0
		m.neutral = true
		return mmoSystemNone
	}
	if m.neutral {
		if in.quiet {
			m.neutral = false
		}
		return mmoSystemNone
	}
	if !m.open {
		return mmoSystemNone
	}
	if in.escape {
		if m.confirm {
			m.begin(false)
		} else {
			m.close()
		}
		return mmoSystemNone
	}
	// Combined navigation + activation is never destructive.
	if in.choose {
		if m.focus == mmoSystemStay {
			m.focus = mmoSystemLeave
		} else {
			m.focus = mmoSystemStay
		}
		m.pressed = 0
		return mmoSystemNone
	}
	action := 0
	if in.press {
		m.pressed = in.hit
		if in.hit != 0 {
			m.focus = in.hit
		}
		return mmoSystemNone
	}
	// Recover a missed release edge only when a press was observed inside
	// this exact focused modal and the same button is now physically up.
	if in.release || (m.pressed != 0 && !in.down) {
		if m.pressed == in.hit {
			action = in.hit
		}
		m.pressed = 0
	} else if in.activate && !in.down {
		m.pressed = 0
		action = m.focus
	}
	switch action {
	case mmoSystemStay:
		if m.confirm {
			m.begin(false)
		} else {
			m.close()
		}
	case mmoSystemLeave:
		if !m.confirm {
			m.begin(true)
		} else if canLogout {
			m.close()
			return mmoSystemLogout
		}
	}
	return mmoSystemNone
}

func (g *mmoShell) stopForMMOSystemMenu() {
	// Same idempotent Stop/heartbeat route as F1. The menu never places a
	// new input sequence or substitutes a client pose for server authority.
	g.stopMMOHelpMode()
	g.movement.prediction.interrupt(time.Now())
	g.town.prediction.interrupt(time.Now())
}
func (g *mmoShell) openMMOSystemMenu(confirm bool) {
	if g.auth.AccessToken == "" || g.systemMenu.open {
		return
	}
	g.clearMMOFarmView()
	g.systemMenu.begin(confirm)
	g.stopForMMOSystemMenu()
}

// Called after poll/recovery; those paths may quarantine the frame after
// mmoFocusInput has already sampled readiness. An active recovery can still
// be explicitly left, but never via a gesture begun in a different phase.
func (g *mmoShell) stepMMOSystemMenu(in mmoSystemInput, before mmoAutoRecovery) mmoSystemAction {
	if g.inputFocusBlocked || before.active != g.recovery.active ||
		(before.active && (before.kind != g.recovery.kind || before.owner != g.recovery.owner || before.epoch != g.recovery.epoch)) {
		in.ready = false
	}
	return g.systemMenu.step(in, g.pending == nil || g.recovery.active)
}

func (g *mmoShell) updateMMOSystemMenu(ready bool, before mmoAutoRecovery) {
	q := mmoHelpRuntimeInput(ready)
	x, y := e.CursorPosition()
	hit := 0
	if mmoSystemStayBox.contains(x, y) {
		hit = mmoSystemStay
	}
	if mmoSystemLeaveBox.contains(x, y) {
		hit = mmoSystemLeave
	}
	tap := inpututil.IsKeyJustPressed
	in := mmoSystemInput{ready: q.ready && q.focused, quiet: q.quiet, escape: tap(e.KeyEscape) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) || farmPadTap(e.StandardGamepadButtonRightRight), choose: tap(e.KeyTab) || tap(e.KeyArrowLeft) || tap(e.KeyArrowRight) || farmPadTap(e.StandardGamepadButtonLeftLeft) || farmPadTap(e.StandardGamepadButtonLeftRight), activate: tap(e.KeyEnter) || farmPadTap(e.StandardGamepadButtonRightBottom), press: q.press, release: q.release, down: q.down, hit: hit}
	g.stopForMMOSystemMenu()
	// Recovery is always ticked before the overlay. If an ordinary command
	// is in flight, wait for it to settle instead of cancelling it blindly.
	if g.stepMMOSystemMenu(in, before) == mmoSystemLogout {
		if g.recovery.active {
			g.logoutMMORecovery()
		} else {
			g.logout()
		}
	}
}

// One Esc edge has one route, before any new gameplay hotkeys. Existing
// panel cancel/receipt mechanisms own their retained in-flight work.
func (g *mmoShell) handleMMOSystemEscape(now time.Time) {
	switch {
	case g.helpUI.open:
		g.closeMMOHelp()
	case g.helpUI.releaseBlocked:
		// The existing release gate owns this edge.
	case g.farmMap.phase != "":
		if g.farmMap.phase == "reading" {
			g.farmMap.abandoned = true
		} else {
			g.closeMMOFarmMap()
		}
	case g.fishingLocked():
		// Existing exact-handle close/tombstone path, no implicit logout.
		g.updateMMOFishing(true, now)
	case g.journal.ui.open:
		g.updateMMOJournal(true, now)
	case g.indoor.build.review != nil:
		g.indoor.build.review = nil
		g.indoor.build.accept = false
	case g.indoor.build.panel.build:
		if s, _, _, ok := g.indoorProjection(); ok {
			g.toggleMMOIndoorBuild(s)
		} else {
			g.indoor.build.panel.build = false
		}
	case g.townMarket.open:
		if g.townMarket.review != nil {
			g.townMarket.interrupt()
		} else {
			g.closeMMOTownMarket()
		}
	case g.townShop.open:
		if g.townShop.review != nil || g.townShop.serviceReview != nil {
			g.townShop.interrupt()
		} else {
			g.closeMMOTownShop()
		}
	case g.town.panel != nil && g.town.panel.open:
		g.town.panel.open = false
		g.town.panel.press = ""
		if g.town.mode == "choose" {
			g.resetMMOTown()
		}
	case g.cadencePending():
		g.advanceCadence(false, true)
		return
	case g.productive.open:
		if g.productive.review != nil {
			g.productive.review = nil
		} else {
			g.closeMMOProductive()
		}
	case g.building.open:
		if g.building.review != nil || g.building.source != nil || g.building.specialSource != nil {
			g.cancelMMOBuildReview()
		} else {
			g.closeMMOBuild()
		}
	case g.shipping.open || g.shipping.bag.open:
		if g.shipping.work.review != nil {
			g.shipping.work.review = nil
		} else if g.shipping.armed || g.shipping.review != nil {
			g.disarmMMOShipment()
		} else {
			g.closeMMOShipping()
		}
	case g.town.mode == "" && g.indoor.mode == "" && g.commands.kind != "":
		g.commands.kind = ""
		// Preserve status/receipt error text during uncertainty.
		if g.commands.retry == nil && !g.commands.busy {
			g.notice = ""
		}
	default:
		g.openMMOSystemMenu(false)
	}
	g.stopForMMOSystemMenu()
	// Panels retain their own neutral checks. This additional latch protects
	// the same Esc release and any simultaneous held key from click-through.
	if !g.systemMenu.open {
		g.systemMenu.neutral = true
	}
}

func (g *mmoShell) drawMMOSystemMenu(dst *e.Image) {
	m := &g.systemMenu
	if !m.open || g.ui == nil || g.auth.AccessToken == "" {
		return
	}
	fill(dst, 0, 0, 1280, 720, rgb{13, 25, 19, 176})
	mocLaDraw(dst, "panel_paper", box{348, 235, 584, 265})
	title, detail, left, right := "Tạm dừng", "Server và thời gian thực vẫn tiếp tục chạy.", "Tiếp tục chơi", "Đăng xuất"
	if m.confirm {
		title, detail, left, right = "Đăng xuất khỏi game?", "Tiến trình đã xác nhận vẫn được lưu trên server.", "Quay lại", "Xác nhận đăng xuất"
	}
	g.ui.center(dst, 640, 260, title, 30, mocLaInk)
	g.ui.fitLabel(dst, 385, 315, 510, detail, 19, mocLaInk)
	if g.recovery.active {
		g.ui.fitLabel(dst, 385, 344, 510, "Đang tự xác minh tiến trình và lệnh cũ.", 17, mocLaMuted)
	} else if g.pending != nil {
		g.ui.fitLabel(dst, 385, 344, 510, "Chờ yêu cầu hiện tại kết thúc trước khi đăng xuất.", 17, mocLaMuted)
	}
	g.button(dst, mmoSystemStayBox, left, m.focus == mmoSystemStay)
	g.button(dst, mmoSystemLeaveBox, right, m.focus == mmoSystemLeave)
	g.ui.center(dst, 640, 460, "Esc: quay lại · Tab / Trái / Phải: chọn · Enter: xác nhận", 15, mocLaMuted)
}
