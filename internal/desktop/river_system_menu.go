package desktop

import (
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Presentation only. Existing saveExit remains the sole guarded close path;
// opening/closing Pause itself never calls a save or mutates the farm.
type riverSystemMenu struct {
	open, neutral  bool
	focus, pressed int
}

const (
	riverSystemStay  = 1
	riverSystemLeave = 2
)

var riverSystemStayBox = box{380, 388, 250, 54}
var riverSystemLeaveBox = box{650, 388, 250, 54}

type riverSystemInput struct {
	focused, quiet, escape, choose, activate, press, release, down bool
	hit                                                            int
}

func (p *riverSystemMenu) blocks() bool { return p.open || p.neutral }
func (p *riverSystemMenu) begin() {
	*p = riverSystemMenu{open: true, neutral: true, focus: riverSystemStay}
}
func (p *riverSystemMenu) close() { *p = riverSystemMenu{neutral: true} }

// Returns true only when the player explicitly selects the exit review. The
// review starts with Stay focused and a second physical neutral latch.
func (p *riverSystemMenu) step(in riverSystemInput) bool {
	if !in.focused {
		p.pressed = 0
		p.neutral = true
		return false
	}
	if p.neutral {
		if in.quiet {
			p.neutral = false
		}
		return false
	}
	if !p.open {
		return false
	}
	if in.escape {
		p.close()
		return false
	}
	if in.choose {
		if p.focus == riverSystemStay {
			p.focus = riverSystemLeave
		} else {
			p.focus = riverSystemStay
		}
		p.pressed = 0
		return false
	}
	action := 0
	if in.press {
		p.pressed = in.hit
		if in.hit != 0 {
			p.focus = in.hit
		}
		return false
	}
	// A missed release edge is safe to recover only after an observed
	// press in this modal, with the same hitbox now physically up.
	if in.release || (p.pressed != 0 && !in.down) {
		if p.pressed == in.hit {
			action = in.hit
		}
		p.pressed = 0
	} else if in.activate && !in.down {
		action = p.focus
	}
	switch action {
	case riverSystemStay:
		p.close()
	case riverSystemLeave:
		p.neutral = true
		p.focus = riverSystemStay
		return true
	}
	return false
}

// No held action, movement, selection, mouse press/release or input edge from
// the prior screen may survive the opening/closing frame.
func riverSystemPhysicalInput() riverSystemInput {
	tap := inpututil.IsKeyJustPressed
	x, y := e.CursorPosition()
	in := riverSystemInput{
		focused:  e.IsFocused(),
		quiet:    len(inpututil.AppendPressedKeys(nil)) == 0 && len(inpututil.AppendJustReleasedKeys(nil)) == 0,
		escape:   tap(e.KeyEscape) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight),
		choose:   tap(e.KeyTab) || tap(e.KeyArrowLeft) || tap(e.KeyArrowRight),
		activate: tap(e.KeyEnter), press: inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft),
		release: inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft), down: e.IsMouseButtonPressed(e.MouseButtonLeft),
	}
	if riverSystemStayBox.contains(x, y) {
		in.hit = riverSystemStay
	} else if riverSystemLeaveBox.contains(x, y) {
		in.hit = riverSystemLeave
	}
	for _, b := range []e.MouseButton{e.MouseButtonLeft, e.MouseButtonRight, e.MouseButtonMiddle} {
		if e.IsMouseButtonPressed(b) || inpututil.IsMouseButtonJustReleased(b) {
			in.quiet = false
		}
	}
	wx, wy := e.Wheel()
	if wx != 0 || wy != 0 {
		in.quiet = false
	}
	for _, id := range e.AppendGamepadIDs(nil) {
		if !e.IsStandardGamepadLayoutAvailable(id) {
			continue
		}
		for b := e.StandardGamepadButton(0); b <= e.StandardGamepadButtonMax; b++ {
			if e.IsStandardGamepadButtonPressed(id, b) || inpututil.IsStandardGamepadButtonJustReleased(id, b) {
				in.quiet = false
			}
		}
		if dx, dy := riverStickAxes(e.StandardGamepadAxisValue(id, e.StandardGamepadAxisLeftStickHorizontal),
			e.StandardGamepadAxisValue(id, e.StandardGamepadAxisLeftStickVertical)); dx != 0 || dy != 0 {
			in.quiet = false
		}
		in.escape = in.escape || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonRightRight)
		in.choose = in.choose || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonLeftLeft) || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonLeftRight)
		in.activate = in.activate || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonRightBottom)
	}
	return in
}

// All old panels retain their own Esc semantics, including the interior
// placement ticket and the already-confirmed save exit failure dialog.
func (g *riverGame) riverEscapeExistingModal() bool {
	return g.cropReview != nil || g.townModalOpen() || g.inv.open || g.cropPicker ||
		g.farmPanel.open || g.siloPanel.open || g.hivePanel.open || g.warehousePanel.open ||
		g.s.InInterior() && (g.interiorUI.build || g.interiorUI.ticket != nil)
}

func (g *riverGame) neutralizeRiverSystemInput() {
	g.velocity = world.Vec{}
	g.detour.Reset()
	g.mouseWorld = false
	g.pressedHUD, g.armedHUD, g.townUI.pressed = 0, 0, 0
	g.slotMouse = riverSlotPress{}
	g.disarmRiverMouseAcquire()
	g.mouseSleep = riverMouseSleepPress{}
}

// Called for a single, fresh Esc/B (not old right-click cancellation), only
// once higher-priority legacy panels have yielded. Consume the whole input
// frame so E, B, F6, a held click, etc. cannot perform a second action.
func (g *riverGame) routeRiverSystemEscape() error {
	active := g.s != nil && !g.s.InTown() && !g.s.InInterior()
	switch {
	case g.fishing.selected:
		v, _ := g.fishingStatus()
		if v.Phase == r.FishingIdle || v.Phase == r.FishingPending {
			g.fishingDisarm(true) // preserves any durable pending catch
			g.fishing.selected = false
			g.say("Đã cất cần câu.")
		} else {
			g.fishingStep(riverInput{cancel: true}, int64(g.frame))
		}
	case active && (g.build || g.swing != nil || g.held > 0 || g.moving >= 0 || g.penInspectOn ||
		g.forestryBuild.active || g.hiveBuildActive() || g.plantClear.active || g.armedHUD != 0 || g.pressedHUD != 0):
		// Existing cancellation owns build tickets and committed swing timing.
		if err := g.stepRiver(riverInput{cancel: true}, g.mouseX, g.mouseY, false); err != nil {
			return err
		}
	case active && g.activeRiverHotbarSlot() != 0:
		g.emptyRiverHand()
		g.say("Tay không")
	default:
		g.systemMenu.begin()
	}
	g.systemMenu.neutral = true
	g.neutralizeRiverSystemInput()
	return nil
}

// Window X inside a Pause/release gate must not fall through to the
// ordinary direct autosave-and-close branch. Preserve any existing failure
// or exit review and keep Stay selected on every close request.
func (g *riverGame) requestRiverSystemExit() {
	g.neutralizeRiverSystemInput()
	g.systemMenu.neutral = true
	g.systemMenu.pressed = 0
	if g.saveExit.open {
		g.saveExit.discard = false
		return
	}
	g.systemMenu.begin()
	g.saveExit = riverSaveExit{open: true, saveBeforeExit: true}
}

func (g *riverGame) updateRiverSystemMenu() error {
	in := riverSystemPhysicalInput()
	g.neutralizeRiverSystemInput()
	if g.systemMenu.open && g.saveExit.open {
		if !in.focused || g.systemMenu.neutral {
			if !in.focused {
				// A navigation choice from before focus loss never
				// remains the destructive default on return.
				g.saveExit.discard = false
			}
			g.systemMenu.step(in)
			return nil
		}
		// Keep the original guarded save/exit behavior, including its
		// failure dialog and CAS conflict protection; never bypass it.
		saveFirst := g.saveExit.saveBeforeExit
		chosen := g.updateRiverSaveExit()
		if !g.saveExit.open || chosen {
			g.systemMenu.neutral = true
		}
		return g.finishRiverSaveExit(chosen, saveFirst, g.writeRiverObserved)
	}
	if g.systemMenu.step(in) {
		g.requestRiverSystemExit()
	}
	return nil
}

func (g *riverGame) drawRiverSystemMenu(dst *e.Image) {
	if !g.systemMenu.open || g.ui == nil {
		return
	}
	fill(dst, 0, 0, 1280, 720, rgb{13, 25, 19, 176})
	mocLaDraw(dst, "panel_paper", box{348, 235, 584, 265})
	g.ui.center(dst, 640, 260, "Tạm dừng", 30, mocLaInk)
	g.ui.fitLabel(dst, 385, 315, 510, "Tiến trình theo thời gian thực vẫn tiếp tục.", 19, mocLaInk)
	g.ui.fitLabel(dst, 385, 344, 510, "Thoát cần xác nhận và lưu tiến trình trước.", 17, mocLaMuted)
	right := "Lưu và thoát"
	if g.path == "" {
		right = "Thoát xem thử"
	}
	for i, b := range []box{riverSystemStayBox, riverSystemLeaveBox} {
		label := "Tiếp tục chơi"
		if i == 1 {
			label = right
		}
		x, y := e.CursorPosition()
		fg := mocLaButton(dst, b, i == 0, true, g.systemMenu.focus == i+1, b.contains(x, y))
		g.ui.center(dst, float64(b.x+b.w/2), float64(b.y+16), label, 19, fg)
	}
	g.ui.center(dst, 640, 460, "Esc: quay lại · Tab / Trái / Phải: chọn · Enter: xác nhận", 15, mocLaMuted)
}
