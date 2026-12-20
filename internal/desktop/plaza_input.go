package desktop

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type plazaKeys struct{ festival, stroll, corners, padChord, calendar bool }

func (k plazaKeys) any() bool { return k.festival || k.stroll || k.corners || k.calendar }
func (k *plazaKeys) merge(q plazaKeys) {
	k.festival = k.festival || q.festival
	k.stroll = k.stroll || q.stroll
	k.corners = k.corners || q.corners
	k.padChord = k.padChord || q.padChord
	k.calendar = k.calendar || q.calendar
}
func plazaKeyboard() plazaKeys {
	return plazaKeys{festival: just(ebiten.KeyU), stroll: just(ebiten.KeyG), corners: just(ebiten.KeyD), calendar: just(ebiten.KeyC)}
}
func plazaPad(id ebiten.GamepadID) plazaKeys {
	p := func(b ebiten.StandardGamepadButton) bool { return inpututil.IsStandardGamepadButtonJustPressed(id, b) }
	h := func(b ebiten.StandardGamepadButton) bool { return ebiten.IsStandardGamepadButtonPressed(id, b) }
	lb, rb, lt, rt := h(ebiten.StandardGamepadButtonFrontTopLeft), h(ebiten.StandardGamepadButtonFrontTopRight), h(ebiten.StandardGamepadButtonFrontBottomLeft), h(ebiten.StandardGamepadButtonFrontBottomRight)
	return plazaKeys{festival: lb && p(ebiten.StandardGamepadButtonFrontTopRight), stroll: p(ebiten.StandardGamepadButtonRightStick), corners: rt && p(ebiten.StandardGamepadButtonLeftStick), padChord: lb || rb || lt || rt, calendar: p(ebiten.StandardGamepadButtonCenterLeft)}
}
