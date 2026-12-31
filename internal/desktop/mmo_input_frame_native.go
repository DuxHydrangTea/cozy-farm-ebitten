//go:build !js

package desktop

import (
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type mmoButton struct{ held, pressed, released bool }
type mmoPad struct {
	buttons [e.StandardGamepadButtonMax + 1]mmoButton
	x, y    float64
}

// One tick per shell, stable across polling and modal transitions.
// Login text stays local to the focused editor.
type mmoInputFrame struct {
	focused                 bool
	x, y                    int
	scroll                  bool
	keys                    [e.KeyMax + 1]mmoButton
	scratch                 []e.Key
	heldCount, releaseCount int
	backspaceTicks          int
	mouse                   [e.MouseButtonMax + 1]mmoButton
	ids                     []e.GamepadID
	pads                    []mmoPad
	firstPadDown            bool
	stick                   riverInput
}

func (f *mmoInputFrame) sample() {
	f.focused = e.IsFocused()
	f.backspaceTicks = inpututil.KeyPressDuration(e.KeyBackspace)
	f.x, f.y = e.CursorPosition()
	dx, dy := e.Wheel()
	f.scroll = dx != 0 || dy != 0
	clear(f.keys[:])
	f.scratch = inpututil.AppendPressedKeys(f.scratch[:0])
	f.heldCount = len(f.scratch)
	for _, k := range f.scratch {
		if devKey(k) {
			f.heldCount--
		}
		f.keys[k].held = true
		f.keys[k].pressed = inpututil.IsKeyJustPressed(k)
	}
	f.scratch = inpututil.AppendJustReleasedKeys(f.scratch[:0])
	f.releaseCount = len(f.scratch)
	for _, k := range f.scratch {
		if devKey(k) {
			f.releaseCount--
		}
		f.keys[k].released = true
	}
	for b := e.MouseButton(0); b <= e.MouseButtonMax; b++ {
		f.mouse[b] = mmoButton{e.IsMouseButtonPressed(b), inpututil.IsMouseButtonJustPressed(b), inpututil.IsMouseButtonJustReleased(b)}
	}
	f.pads = f.pads[:0]
	f.ids = e.AppendGamepadIDs(f.ids[:0])
	f.stick = riverInput{}
	f.firstPadDown = false
	for _, id := range f.ids {
		if !e.IsStandardGamepadLayoutAvailable(id) {
			continue
		}
		p := mmoPad{x: e.StandardGamepadAxisValue(id, e.StandardGamepadAxisLeftStickHorizontal), y: e.StandardGamepadAxisValue(id, e.StandardGamepadAxisLeftStickVertical)}
		for b := e.StandardGamepadButton(0); b <= e.StandardGamepadButtonMax; b++ {
			p.buttons[b] = mmoButton{e.IsStandardGamepadButtonPressed(id, b), inpututil.IsStandardGamepadButtonJustPressed(id, b), inpututil.IsStandardGamepadButtonJustReleased(id, b)}
		}
		if len(f.pads) == 0 {
			f.stick.applyRiverStick(p.x, p.y)
			f.firstPadDown = p.buttons[e.StandardGamepadButtonRightBottom].held
		}
		f.pads = append(f.pads, p)
	}
}
func (f *mmoInputFrame) down(k e.Key) bool                 { return f.keys[k].held }
func (f *mmoInputFrame) tap(k e.Key) bool                  { return f.keys[k].pressed }
func (f *mmoInputFrame) mouseDown(b e.MouseButton) bool    { return f.mouse[b].held }
func (f *mmoInputFrame) mouseTap(b e.MouseButton) bool     { return f.mouse[b].pressed }
func (f *mmoInputFrame) mouseRelease(b e.MouseButton) bool { return f.mouse[b].released }
func (f *mmoInputFrame) padTap(b e.StandardGamepadButton) bool {
	for _, p := range f.pads {
		if p.buttons[b].pressed {
			return true
		}
	}
	return false
}
func (f *mmoInputFrame) cancel() bool   { return f.tap(e.KeyEscape) }
func (f *mmoInputFrame) interact() bool { return f.tap(e.KeyE) }
func (f *mmoInputFrame) mapToggle() bool {
	return f.tap(e.KeyF4) || f.padTap(e.StandardGamepadButtonFrontBottomLeft)
}
func (f *mmoInputFrame) idle() bool {
	for _, b := range [...]e.MouseButton{e.MouseButtonLeft, e.MouseButtonRight, e.MouseButtonMiddle} {
		if f.mouseDown(b) || f.mouseRelease(b) {
			return false
		}
	}
	return f.heldCount == 0 && f.releaseCount == 0 && !f.scroll
}

func (f *mmoInputFrame) primary() mmoButton { return f.mouse[e.MouseButtonLeft] }

func (f *mmoInputFrame) mapPin() riverMapPinInput {
	var down, hit func(e.StandardGamepadButton) bool
	if len(f.pads) > 0 {
		down = func(b e.StandardGamepadButton) bool { return f.pads[0].buttons[b].held }
		hit = func(b e.StandardGamepadButton) bool { return f.pads[0].buttons[b].pressed }
	}
	return mapPinActions(f.x, f.y, f.primary().pressed, f.primary().released, f.down, f.tap, down, hit)
}

// Read only while editing the login form. Never retain credentials in
// a reusable input frame or a recorded gameplay replay.
func (f *mmoInputFrame) loginChars() []rune { return e.AppendInputChars(nil) }
