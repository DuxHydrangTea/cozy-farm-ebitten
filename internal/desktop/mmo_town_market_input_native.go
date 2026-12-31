//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	e "github.com/hajimehoshi/ebiten/v2"
	"slices"
	"time"
)

func (g *mmoShell) marketNeutral() bool {
	if g.controls.heldCount != 0 || g.controls.mouseDown(e.MouseButtonLeft) || g.controls.mouseDown(e.MouseButtonRight) {
		return false
	}
	for _, pad := range g.controls.pads {
		for _, b := range []e.StandardGamepadButton{e.StandardGamepadButtonRightBottom, e.StandardGamepadButtonRightRight, e.StandardGamepadButtonLeftLeft, e.StandardGamepadButtonLeftRight, e.StandardGamepadButtonLeftTop, e.StandardGamepadButtonLeftBottom} {
			if pad.buttons[b].held {
				return false
			}
		}
	}
	return true
}
func (g *mmoShell) updateMMOTownMarket() bool {
	p := &g.townMarket
	if !p.open {
		return false
	}
	g.town.pump.set(protocol.DirectionStop)
	g.town.requireNeutral = true
	if g.marketLocked() {
		p.pressed = 0
		return true
	}
	scope, s, ok := g.marketProjection()
	if !ok {
		g.closeMMOTownMarket()
		g.notify(msgCounterChanged)
		return true
	}
	if old := p.review; old != nil && (scope != old.scope || g.preview.s != old.state || g.loaded.Farm.Revision != old.revision || !p.readAt.Equal(old.readAt) || !g.marketFresh(time.Now())) {
		p.interrupt()
		p.message = "Phiếu đã đổi hoặc dữ liệu cũ. Làm mới giá và xem lại."
	}
	if p.neutral {
		if g.marketNeutral() {
			p.neutral = false
			p.pressed = 0
		}
		return true
	}
	key := g.controls.tap
	if key(e.KeyEscape) || g.controls.padTap(e.StandardGamepadButtonRightRight) || g.controls.mouseTap(e.MouseButtonRight) {
		if p.review != nil {
			p.interrupt()
		} else {
			g.closeMMOTownMarket()
		}
		return true
	}
	buttons := g.marketButtons(s)
	var active []int
	for _, b := range buttons {
		if b.enabled {
			active = append(active, b.id)
		}
	}
	i := slices.Index(active, p.focus)
	if i < 0 && len(active) > 0 {
		p.focus = active[0]
		i = 0
	}
	if len(active) > 0 {
		if key(e.KeyArrowUp) || key(e.KeyArrowLeft) || g.controls.padTap(e.StandardGamepadButtonLeftTop) || g.controls.padTap(e.StandardGamepadButtonLeftLeft) {
			p.focus = active[(i+len(active)-1)%len(active)]
			return true
		}
		if key(e.KeyArrowDown) || key(e.KeyArrowRight) || key(e.KeyTab) || g.controls.padTap(e.StandardGamepadButtonLeftBottom) || g.controls.padTap(e.StandardGamepadButtonLeftRight) {
			p.focus = active[(i+1)%len(active)]
			return true
		}
		if key(e.KeyEnter) || key(e.KeySpace) || g.controls.padTap(e.StandardGamepadButtonRightBottom) {
			g.marketActivate(s, p.focus)
			return true
		}
	}
	x, y := g.controls.x, g.controls.y
	hit := 0
	for _, b := range buttons {
		if b.enabled && b.b.contains(x, y) {
			hit = b.id
			break
		}
	}
	if g.controls.mouseTap(e.MouseButtonLeft) {
		p.pressed = hit
	}
	if g.controls.mouseRelease(e.MouseButtonLeft) {
		armed := p.pressed
		p.pressed = 0
		if armed != 0 && armed == hit {
			g.marketActivate(s, hit)
		}
	}
	return true
}
