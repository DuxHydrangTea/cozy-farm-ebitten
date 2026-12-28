package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/world"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// River uses a lightweight Game only for UI/font rendering. Never call the
// Classic preferences menu (which expects Classic gameplay and hotbar state).
type riverMotionPreference struct {
	reduced bool
	write   func(bool) error
	status  string
}

func newNativeRiverMotionPreference(base string, persistent bool) riverMotionPreference {
	if !persistent {
		return riverMotionPreference{status: "Chỉ áp dụng trong phiên thử này."}
	}
	s, err := save.OpenStore(base)
	if err != nil {
		return riverMotionPreference{status: "Không đọc được tùy chọn · chỉ áp dụng trong phiên."}
	}
	p, rev, err := s.ObserveRiverMotion()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return riverMotionPreference{status: "Không đọc được tùy chọn · chỉ áp dụng trong phiên."}
	}
	return riverMotionPreference{
		reduced: p.ReducedMotion,
		write: func(v bool) error {
			return s.SaveRiverMotion(save.RiverMotionPreferences{ReducedMotion: v}, &rev)
		},
	}
}

// The first browser visit uses the OS preference; an explicit stored choice,
// including false, wins. Storage failure leaves a usable session preference.
func loadRiverBrowserMotion(defaultReduced bool, read func() (string, bool, error), write func(string) error) riverMotionPreference {
	p := riverMotionPreference{reduced: defaultReduced}
	raw, found, err := read()
	if err != nil {
		p.status = "Không đọc được tùy chọn · chỉ áp dụng trong phiên."
		return p
	}
	if found {
		switch raw {
		case "true":
			p.reduced = true
		case "false":
			p.reduced = false
		default:
			p.status = "Tùy chọn không hợp lệ · chỉ áp dụng trong phiên."
			return p
		}
	}
	if write != nil {
		p.write = func(v bool) error { return write(fmt.Sprint(v)) }
	}
	return p
}

func (p *riverMotionPreference) label() string {
	if p.reduced {
		return "Giảm chuyển động: Bật"
	}
	return "Giảm chuyển động: Tắt"
}

func (p *riverMotionPreference) toggle() {
	p.reduced = !p.reduced
	if p.write == nil {
		p.status = "Chỉ áp dụng trong phiên này."
	} else if err := p.write(p.reduced); err != nil {
		p.status = "Không lưu được tùy chọn · chỉ áp dụng trong phiên."
	} else {
		p.status = "Đã lưu tùy chọn."
	}
}

// All presentation clocks settle on either direction of the preference
// change. Keep actual state, notices/receipt strings, sequence watermarks,
// and essential fishing bite/ready indications. No stale FX can replay when
// the player disables reduced motion again.
func (g *riverGame) applyRiverMotion(p *riverMotionPreference) {
	if g.ui == nil || p == nil {
		return
	}
	g.ui.reduced = p.reduced
	g.timedFeel.ready = nil
	g.farmPanel.clearTimedEffects()
	g.miningFeel.impact = riverMiningImpact{}
	g.effects = nil // renderer-only field effects, never a gameplay impact
	g.treeFX.settle()
	g.hiveBees.settle()
	g.originalFX.discoveryLife = 0
	g.originalFX.discoveryScope = ""
	g.originalFX.steamAge = 0
	g.forge.settleSparks()
	for i := range g.forge.receipts {
		if q := &g.forge.receipts[i]; q.sequence != 0 && q.age < 18 {
			q.age = 18 // keep the remaining static badge, end warming pulse
		}
	}
	g.residentOrders.feel.settle()
	g.residentOrders.feel.reduced = p.reduced
	g.kitchenPanel.flash = 0
	g.marketPanel.flash = 0
	g.affinityPanel.flash = 0
	g.gardenBoard.flash = 0
	g.gardenCeremonyFlash = 0
}

// This independent gate lives only while the containing Help is active.
// Close, save/preemption, focus loss, or resize must call it inactive or
// blocked before processing any event; it requires neutral then fresh input.
type riverMotionGate struct {
	active, neutral, armed bool
	viewport               [2]int
}

type riverMotionInput struct {
	active, focused, blocked  bool
	viewport                  [2]int
	hit, press, down, release bool
	toggleTap, toggleDown     bool
}

func (g *riverMotionGate) step(in riverMotionInput) bool {
	if !in.active || !in.focused || in.blocked {
		*g = riverMotionGate{}
		return false
	}
	if !g.active || in.viewport != ([2]int{}) && in.viewport != g.viewport {
		*g = riverMotionGate{active: true, viewport: in.viewport}
	}
	if !g.neutral {
		if !in.press && !in.down && !in.release && !in.toggleTap && !in.toggleDown {
			g.neutral = true
		}
		return false
	}
	if in.toggleTap {
		fire := !g.armed && !in.press && !in.down && !in.release
		g.armed, g.neutral = false, false
		return fire
	}
	if in.toggleDown {
		g.armed, g.neutral = false, false
		return false
	}
	if in.press {
		g.armed = in.hit
	}
	if (in.down || in.release) && !in.hit {
		g.armed = false
	}
	if in.release {
		fire := g.armed && in.hit
		g.armed, g.neutral = false, false
		return fire
	}
	if !in.down && !in.press {
		g.armed = false
	}
	return false
}

// Logical bounds remain separate from the tool bar. These boxes are consumed
// only by existing paused Help, never by movement, fishing or build input.
var riverMotionFarmHelp = box{552, 102, 208, 46}
var riverMotionTownHelp = box{620, 116, 260, 46}
var riverMotionInteriorHelp = box{490, 240, 300, 48}

func (g *riverGame) drawRiverMotionOption(dst *e.Image, b box, p *riverMotionPreference, armed bool) {
	if g.ui == nil || p == nil {
		return
	}
	x, y, w := float64(b.x), float64(b.y), float64(b.w)
	fg := mocLaButton(dst, b, p.reduced, true, armed, false)
	g.ui.fitLabel(dst, x+8, y+3, w-16, p.label(), 19, fg)
	g.ui.fitLabel(dst, x+8, y+24, w-16, "F7 / A · Bật/tắt", 13, fg)
}

// Only the ordinary River profile enables persistence. A check, a preview,
// crop review, or arbitrary fixture path never opens the real UI options.
func riverNativeSessionMotion(path string, check, review bool) riverMotionPreference {
	if check || review || path == "" {
		return newNativeRiverMotionPreference("", false)
	}
	base, err := os.UserConfigDir()
	if err != nil || filepath.Clean(path) != filepath.Join(base, "CozyFarmGolang", "river-v1.json") {
		return newNativeRiverMotionPreference("", false)
	}
	return newNativeRiverMotionPreference(base, true)
}

var riverMotionTownOpen = box{1050, 345, 155, 40}
var riverMotionInteriorClose = box{560, 378, 160, 48}

// The button's gate observes the actual frame edges, never a held control
// masquerading as a new confirm. A save or a higher-priority modal consumes
// the frame before this function; the Update defer drops stale presses.
func (g *riverGame) motionOutsideSize() [2]int {
	v := g.motionViewport.Load()
	if v != 0 {
		return [2]int{int(v >> 32), int(uint32(v))}
	}
	w, h := e.WindowSize()
	return [2]int{w, h}
}
func (g *riverGame) riverMotionRuntimeInput(b box, active, blocked, toggle bool) riverMotionInput {
	x, y := e.CursorPosition()
	in := riverMotionInput{active: active, focused: e.IsFocused(), blocked: blocked,
		viewport: g.motionOutsideSize(), hit: b.contains(x, y),
		press: inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft),
		down:  e.IsMouseButtonPressed(e.MouseButtonLeft), release: inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft)}
	if toggle {
		n := 0
		if e.IsKeyPressed(e.KeyF7) || inpututil.IsKeyJustPressed(e.KeyF7) {
			n++
		}
		in.toggleTap = inpututil.IsKeyJustPressed(e.KeyF7)
		in.toggleDown = e.IsKeyPressed(e.KeyF7)
		for _, id := range e.AppendGamepadIDs(nil) {
			if !e.IsStandardGamepadLayoutAvailable(id) {
				continue
			}
			a := e.StandardGamepadButtonRightBottom
			tap, down := inpututil.IsStandardGamepadButtonJustPressed(id, a), e.IsStandardGamepadButtonPressed(id, a)
			if tap || down {
				n++
			}
			in.toggleTap = in.toggleTap || tap
			in.toggleDown = in.toggleDown || down
		}
		in.blocked = in.blocked || n > 1
	}
	return in
}

func (g *riverGame) processRiverMotionHelp(in riverMotionInput) bool {
	// Guard this seam too, so test/review callers cannot accidentally apply
	// a toggle outside the paused Help screen.
	in.active = in.active && g.help && g.ui != nil
	if !g.motionGate.step(in) {
		return false
	}
	g.motion.reduced = g.ui.reduced
	g.motion.toggle()
	g.applyRiverMotion(&g.motion)
	return true
}
func (g *riverGame) runRiverMotionHelp(b box, blocked bool) {
	g.motionFrameSeen = true
	g.processRiverMotionHelp(g.riverMotionRuntimeInput(b, g.help, blocked, true))
}

func (g *riverGame) drawCurrentRiverMotion(dst *e.Image, b box) {
	p := g.motion
	if g.ui != nil {
		p.reduced = g.ui.reduced
	}
	g.drawRiverMotionOption(dst, b, &p, g.motionGate.armed || g.inputHints.pad)
}
func (g *riverGame) drawRiverMotionStatus(dst *e.Image, x, y, w float64, ink rgb) {
	status := g.motion.status
	switch {
	case status == "":
		status = "Tùy chọn riêng, không đổi bản lưu."
	case strings.Contains(status, "Không lưu"):
		status = "Không lưu được · chỉ phiên này."
	case strings.Contains(status, "Không đọc"):
		status = "Không đọc được · chỉ phiên này."
	case strings.Contains(status, "không hợp lệ"):
		status = "Tùy chọn lỗi · chỉ phiên này."
	}
	g.ui.fitLabel(dst, x, y, w, status, 14, ink)
}

func (g *riverGame) riverInteriorCloseRuntime() bool {
	return g.motionCloseGate.step(g.riverMotionRuntimeInput(riverMotionInteriorClose, g.help, false, false))
}
func (g *riverGame) riverInteriorHelpFrame(in riverInteriorInput, closeMouse bool) bool {
	if !g.help {
		return false
	}
	g.velocity = world.Vec{}
	// Focus loss or blocked frames settle input, never resume a pressed
	// furniture action when the Help panel closes.
	if !in.focused {
		g.interruptInteriorInput()
		return false
	}
	if in.help || in.cancel || closeMouse {
		g.riverHelpFrame(true, false)
		g.interruptInteriorInput()
		return true
	}
	return false
}
func (g *riverGame) drawRiverInteriorHelp(dst *e.Image) {
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 156})
	mocLaDraw(dst, "panel_paper", box{304, 160, 672, 320})
	g.ui.center(dst, 640, 184, "Trợ giúp · Nhà của bạn", 28, mocLaInk)
	g.drawCurrentRiverMotion(dst, riverMotionInteriorHelp)
	g.drawRiverMotionStatus(dst, 490, 296, 300, bark)
	g.ui.center(dst, 640, 330, g.riverClockModalText()+" · Không thay đổi đồ đạc", 17, bark)
	b := riverMotionInteriorClose
	fg := mocLaButton(dst, b, true, true, g.motionCloseGate.armed, false)
	g.ui.center(dst, 640, mocLaLabelY(b, 17), g.riverHint("Trở về · F1/Esc", "Trở về · R3/B"), 17, fg)
}

// Draw-only skin for the existing modal Help controls; control identity and
// presentControl keyboard/controller hints stay unchanged.
func (g *riverGame) drawMocLaHelpControl(dst *e.Image, c riverControl) {
	c = g.riverPresentControl(c)
	b := c.b
	fg := mocLaButton(dst, b, false, true, g.pressedHUD == c.id, g.hoverHUD() == c.id)
	label := c.label
	if c.key != "" {
		label += " · " + c.key
	}
	g.ui.fitLabel(dst, float64(b.x+8), mocLaLabelY(b, 17), float64(b.w-16), label, 17, fg)
}
