package desktop

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type referenceKeys struct{ vietnamese, controls, tabNext, tabPrev, padNext, padPrev bool }

func (k referenceKeys) any() bool { return k != (referenceKeys{}) }
func (k *referenceKeys) merge(q referenceKeys) {
	k.vietnamese = k.vietnamese || q.vietnamese
	k.controls = k.controls || q.controls
	k.tabNext = k.tabNext || q.tabNext
	k.tabPrev = k.tabPrev || q.tabPrev
	k.padNext = k.padNext || q.padNext
	k.padPrev = k.padPrev || q.padPrev
}
func referenceKeyboard() referenceKeys {
	tab := just(ebiten.KeyTab)
	shift := held(ebiten.KeyShift)
	return referenceKeys{vietnamese: just(ebiten.KeyV), controls: just(ebiten.KeyF), tabNext: tab && !shift, tabPrev: tab && shift}
}
func referencePad(id ebiten.GamepadID) referenceKeys {
	p := func(b ebiten.StandardGamepadButton) bool { return inpututil.IsStandardGamepadButtonJustPressed(id, b) }
	h := func(b ebiten.StandardGamepadButton) bool { return ebiten.IsStandardGamepadButtonPressed(id, b) }
	return referenceKeys{controls: p(ebiten.StandardGamepadButtonRightRight) && h(ebiten.StandardGamepadButtonFrontTopRight) && !h(ebiten.StandardGamepadButtonFrontTopLeft), padNext: p(ebiten.StandardGamepadButtonFrontTopRight), padPrev: p(ebiten.StandardGamepadButtonFrontTopLeft)}
}
