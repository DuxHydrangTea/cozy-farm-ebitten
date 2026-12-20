package desktop

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type errandKeys struct{ open, speed, back, shortest, apply, done, pin, next, clear bool }

func (k errandKeys) any() bool { return k != (errandKeys{}) }
func (k *errandKeys) merge(a errandKeys) {
	k.open = k.open || a.open
	k.speed = k.speed || a.speed
	k.back = k.back || a.back
	k.shortest = k.shortest || a.shortest
	k.apply = k.apply || a.apply
	k.done = k.done || a.done
	k.pin = k.pin || a.pin
	k.next = k.next || a.next
	k.clear = k.clear || a.clear
}
func (g *Game) errandKeyboard() errandKeys {
	if g.menu != navPanel {
		return errandKeys{}
	}
	return errandKeys{open: just(ebiten.KeyT), speed: just(ebiten.KeyW), back: just(ebiten.KeyR), shortest: just(ebiten.KeyS), apply: just(ebiten.KeyP), done: just(ebiten.KeyD), pin: just(ebiten.KeyM), next: just(ebiten.KeyN), clear: just(ebiten.KeyDelete)}
}
func (g *Game) errandPad(id ebiten.GamepadID) errandKeys {
	if g.menu != navPanel {
		return errandKeys{}
	}
	p := func(b ebiten.StandardGamepadButton) bool { return inpututil.IsStandardGamepadButtonJustPressed(id, b) }
	lb := ebiten.IsStandardGamepadButtonPressed(id, ebiten.StandardGamepadButtonFrontTopLeft)
	a, x, y := p(ebiten.StandardGamepadButtonRightBottom), p(ebiten.StandardGamepadButtonRightLeft), p(ebiten.StandardGamepadButtonRightTop)
	return errandKeys{open: p(ebiten.StandardGamepadButtonFrontBottomLeft), speed: p(ebiten.StandardGamepadButtonLeftStick), back: x && !lb, shortest: y && !lb, apply: lb && y, done: lb && a, pin: lb && x, next: p(ebiten.StandardGamepadButtonFrontTopRight), clear: p(ebiten.StandardGamepadButtonFrontBottomRight)}
}
