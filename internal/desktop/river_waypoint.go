package desktop

import (
	"fmt"

	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	controls "cozyfarm.local/golang/pkg/cozykit/input"
)

// A destination belongs to this play session, not to the farm save. It's
// only a bearing/distance marker; it never moves the player or claims a route.
type riverMapPinState struct {
	pin, cursor           r.Cell
	hasPin, cursorVisible bool
	pointer               riverMapPointer
	axis                  r.Cell
	held, landmark        int
	note                  string
}

type riverMapPointer uint8

const (
	riverMapPointerNone riverMapPointer = iota
	riverMapPointerTerrain
	riverMapPointerClose
	riverMapPointerJPEG
)

type riverMapPinInput struct {
	x, y, dx, dy                      int
	press, release, set, clear, cycle bool
	close, lostFocus, jpeg            bool
}

var riverMapPinInk = rgb{255, 157, 186, 255}

func riverMapCellAt(x, y int) (r.Cell, bool) {
	b := riverMapArea
	if !b.contains(x, y) {
		return r.At(-1, -1), false
	}
	return r.At((y-b.y)/riverMapScale, (x-b.x)/riverMapScale), true
}

func riverMapCellPoint(q r.Cell) (float64, float64) {
	b := riverMapArea
	return float64(b.x+q.Col*riverMapScale) + riverMapScale/2.0,
		float64(b.y+q.Row*riverMapScale) + riverMapScale/2.0
}

// The square on the map marks a building's art anchor. Clicking that
// square targets its actual entrance rather than the solid footprint.
func (g *riverGame) riverMapSnapTarget(q r.Cell, x, y float64) r.Cell {
	best := 7.0 * 7.0
	for _, m := range riverMapMarkers(g.renderState()) {
		px, py := riverMapPoint(m.pos)
		d := (px-x)*(px-x) + (py-y)*(py-y)
		if d < best && m.target.Valid() {
			q, best = m.target, d
		}
	}
	return q
}

func (g *riverGame) resetRiverMapPinInput() {
	p := &g.mapPin
	p.cursor = r.Locate(g.renderState().Player)
	p.cursorVisible, p.pointer = false, riverMapPointerNone
	p.axis, p.held, p.landmark = r.Cell{}, 0, -1
	p.note = ""
}

func (g *riverGame) setRiverMapPin(q r.Cell) {
	p := &g.mapPin
	if !q.Valid() || !g.s.Fits(q.Center()) {
		p.note = "Ô này không đi được."
		if p.hasPin {
			p.note += " Giữ nguyên ghim cũ."
		}
		return
	}
	if p.hasPin && p.pin == q {
		p.hasPin = false
		p.note = "Đã bỏ ghim."
		return
	}
	p.hasPin, p.pin = true, q
	p.note = "Đã ghim. Chỉ báo hướng thẳng, không tự tìm đường."
}

func riverMapPointerAt(x, y int) riverMapPointer {
	switch {
	case riverMapArea.contains(x, y):
		return riverMapPointerTerrain
	case riverMapClose.b.contains(x, y):
		return riverMapPointerClose
	case riverMapJPEGBox.contains(x, y):
		return riverMapPointerJPEG
	default:
		return riverMapPointerNone
	}
}

func (g *riverGame) closeRiverMap() {
	g.cancelQueuedFarmJPEG()
	g.mapOpen, g.hoveredHUD = false, 0
	g.mapPin.pointer = riverMapPointerNone
}

func (g *riverGame) stepRiverMapPin(in riverMapPinInput) {
	scene := g.renderState()
	if !g.mapOpen {
		return
	}
	p := &g.mapPin
	if in.lostFocus {
		p.pointer, p.axis, p.held = riverMapPointerNone, r.Cell{}, 0
		g.hoveredHUD = 0
		return
	}
	if in.close {
		g.closeRiverMap()
		return
	}
	// Pin navigation/selection and close retain priority if inputs coincide.
	// A fresh J/R3 click alone owns the JPEG action and cancels any armed
	// map pointer so a later mouse release cannot pin or trigger again.
	if in.jpeg && !in.clear && !in.set && !in.cycle && in.dx == 0 && in.dy == 0 {
		p.pointer = riverMapPointerNone
		g.requestFarmJPEG()
		return
	}
	if in.clear {
		p.hasPin, p.pointer = false, riverMapPointerNone
		p.note = "Đã bỏ ghim."
		return
	}
	if in.press {
		p.pointer = riverMapPointerAt(in.x, in.y)
		// A press that starts while rendering, encoding or in the
		// post-completion debounce cannot acquire a later ready release.
		if p.pointer == riverMapPointerJPEG && !g.farmJPEGReady() {
			p.pointer = riverMapPointerNone
		}
	}

	// Give deliberate keyboard/controller actions priority over a release
	// from the previous pointer owner, including when both arrive together.
	if in.cycle {
		p.axis, p.held = r.Cell{}, 0
		markers := riverMapMarkers(scene)
		for range len(markers) {
			p.landmark = (p.landmark + 1) % len(markers)
			q := markers[p.landmark].target
			if q.Valid() && scene.Fits(q.Center()) {
				p.pointer = riverMapPointerNone
				p.cursor, p.cursorVisible = q, true
				p.note = markers[p.landmark].name + " · Chọn để ghim cửa."
				break
			}
		}
	} else {
		d := r.At(in.dy, in.dx)
		if d == (r.Cell{}) {
			p.axis, p.held = r.Cell{}, 0
		} else {
			if d != p.axis {
				p.axis, p.held = d, 0
			}
			p.held++
			if controls.Repeat(p.held, 17, 4) {
				step := 1
				if p.held >= 37 {
					step = 4
				}
				q := r.At(max(0, min(r.Rows-1, p.cursor.Row+d.Row*step)),
					max(0, min(r.Cols-1, p.cursor.Col+d.Col*step)))
				if q != p.cursor {
					p.pointer = riverMapPointerNone
				}
				p.cursor, p.cursorVisible, p.landmark = q, true, -1
				p.note = ""
			}
		}
	}
	if in.set {
		p.pointer = riverMapPointerNone
		p.cursorVisible = true
		target := p.cursor
		if !scene.Fits(target.Center()) {
			x, y := riverMapCellPoint(target)
			target = g.riverMapSnapTarget(target, x, y)
		}
		g.setRiverMapPin(target)
		return
	}
	if in.release {
		from := p.pointer
		p.pointer = riverMapPointerNone
		if from != riverMapPointerAt(in.x, in.y) {
			return
		}
		switch from {
		case riverMapPointerClose:
			g.closeRiverMap()
		case riverMapPointerJPEG:
			g.requestFarmJPEG()
		case riverMapPointerTerrain:
			q, _ := riverMapCellAt(in.x, in.y)
			p.cursor, p.cursorVisible = q, false
			p.axis, p.held = r.Cell{}, 0
			g.setRiverMapPin(g.riverMapSnapTarget(q, float64(in.x), float64(in.y)))
		}
	}
}

func riverMapPinControls(x, y int) riverMapPinInput {
	var down, hit func(e.StandardGamepadButton) bool
	for _, id := range e.AppendGamepadIDs(nil) {
		if e.IsStandardGamepadLayoutAvailable(id) {
			down = func(b e.StandardGamepadButton) bool { return e.IsStandardGamepadButtonPressed(id, b) }
			hit = func(b e.StandardGamepadButton) bool { return inpututil.IsStandardGamepadButtonJustPressed(id, b) }
			break
		}
	}
	return mapPinActions(x, y, inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft), e.IsKeyPressed, inpututil.IsKeyJustPressed, down, hit)
}

func mapPinActions(x, y int, press, release bool, key, tap func(e.Key) bool, down, hit func(e.StandardGamepadButton) bool) riverMapPinInput {
	l, r, u, d := key(e.KeyArrowLeft), key(e.KeyArrowRight), key(e.KeyArrowUp), key(e.KeyArrowDown)
	in := riverMapPinInput{x: x, y: y,
		press:   press,
		release: release,
		set:     tap(e.KeyEnter),
		clear:   tap(e.KeyBackspace),
		cycle:   tap(e.KeyTab),
		jpeg:    tap(e.KeyJ),
	}
	if down != nil && hit != nil {
		l, r = l || down(e.StandardGamepadButtonLeftLeft), r || down(e.StandardGamepadButtonLeftRight)
		u, d = u || down(e.StandardGamepadButtonLeftTop), d || down(e.StandardGamepadButtonLeftBottom)
		in.set = in.set || hit(e.StandardGamepadButtonRightBottom)
		in.clear = in.clear || hit(e.StandardGamepadButtonRightLeft)
		in.cycle = in.cycle || hit(e.StandardGamepadButtonRightTop)
		in.jpeg = in.jpeg || hit(e.StandardGamepadButtonRightStick)
	}
	axis := func(lo, hi bool) int {
		if lo == hi {
			return 0
		}
		if hi {
			return 1
		}
		return -1
	}
	in.dx, in.dy = axis(l, r), axis(u, d)
	return in
}

func (g *riverGame) riverMapPinBearing() string {
	return g.riverMapPinBearingAt(g.renderState().Player)
}
func (g *riverGame) riverMapPinBearingAt(feet world.Vec) string {
	scene := g.renderState()
	if !g.mapPin.hasPin {
		return ""
	}
	q := g.mapPin.pin
	if !scene.Fits(q.Center()) {
		return "Ô đã bị chặn"
	}
	if world.Dist2(feet, q.Center()) <= float64(r.Tile*r.Tile)/4 {
		return "Đã tới ghim"
	}
	return riverTipBearing(feet, q.Center())
}

// Keep the complete legacy note in its dedicated footer, separate from
// the JPEG title/status/button row and existing pin-control instructions.
var riverMapPinNoteBox = box{123, 663, 1030, 20}
var riverMapPinGuideBox = box{123, 642, 794, 20}

func (g *riverGame) drawRiverMapPinMarks(dst *e.Image) {
	p := g.mapPin
	if p.hasPin {
		x, y := riverMapCellPoint(p.pin)
		// A distinct diamond is easier to distinguish from the legend's
		// building squares and the tan road underneath.
		for dy := -7; dy <= 7; dy++ {
			half := 7 - max(dy, -dy)
			fill(dst, x-float64(half), y+float64(dy), float64(2*half+1), 1, deep)
			if half >= 2 {
				fill(dst, x-float64(half-2), y+float64(dy), float64(2*half-3), 1, riverMapPinInk)
			}
		}
	}
	if p.cursorVisible {
		x, y := riverMapCellPoint(p.cursor)
		border(dst, x-8, y-8, 16, 16, 1, paper)
	}
	if p.note != "" {
		g.ui.fitLabel(dst, float64(riverMapPinNoteBox.x), float64(riverMapPinNoteBox.y), float64(riverMapPinNoteBox.w), p.note, 16, bark)
	} else if p.hasPin {
		g.ui.fitLabel(dst, float64(riverMapPinNoteBox.x), float64(riverMapPinNoteBox.y), float64(riverMapPinNoteBox.w), fmt.Sprintf("Ghim: hàng %d, cột %d", p.pin.Row+1, p.pin.Col+1), 16, bark)
	}
	g.ui.fitLabel(dst, float64(riverMapPinGuideBox.x), float64(riverMapPinGuideBox.y), float64(riverMapPinGuideBox.w), "Nhấp / Enter / A: ghim   ·   Phím hướng / D-pad: di   ·   Tab / Y: cửa   ·   Backspace / X: bỏ", 15, bark)
}

func (g *riverGame) drawRiverWaypointHUD(dst *e.Image) {
	g.drawRiverWaypointAt(dst, g.renderState().Player)
}
func (g *riverGame) drawRiverWaypointAt(dst *e.Image, feet world.Vec) {
	if g.help || g.build || g.mapOpen || g.inv.open || g.cropPicker || g.farmPanel.open || g.saveExit.open {
		return
	}
	if bearing := g.riverMapPinBearingAt(feet); bearing != "" {
		fill(dst, 1050, 250, 155, 48, deep)
		border(dst, 1050, 250, 155, 48, 1, riverMapPinInk)
		g.ui.fitLabel(dst, 1059, 254, 137, "Ghim · hướng thẳng", 14, riverMapPinInk)
		g.ui.fitLabel(dst, 1059, 274, 137, bearing, 15, paper)
	}
}
