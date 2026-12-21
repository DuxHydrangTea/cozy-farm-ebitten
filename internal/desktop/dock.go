package desktop

import (
	"cozyfarm.local/golang/internal/bag"
	"cozyfarm.local/golang/internal/farm"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
	"strings"
)

const (
	dockPause = 88
	dockUse   = 89
)

var (
	bark  = rgb{67, 38, 31, 255}
	oak   = rgb{170, 95, 53, 255}
	honey = rgb{242, 174, 86, 255}
	paper = rgb{255, 232, 178, 255}
)

func (g *Game) pauseBox() box { return box{g.w - 150, g.h - 72, 139, 27} }
func (g *Game) useBox() box   { return box{g.w/2 - 105, g.h - 106, 357, 32} }

func (g *Game) dockAction() (string, int) {
	t := g.nearTarget()
	if t.Kind != "bed" && g.activityChip() == 81 {
		return g.tr("Open chest", "Mở rương"), 81
	}
	if t.Kind == "plot" && (t.Index < 0 || t.Index >= len(g.state.Plots) || g.state.Plots[t.Index].Crop == 0) {
		item := g.state.SelectedItem()
		if farm.SeedCrop(item) != 0 && g.state.Inv[item] > 0 {
			return g.tr("Plant ", "Gieo ") + g.item(item), dockUse
		}
		return g.tr("Choose seeds from your inventory", "Chọn hạt giống trong túi đồ"), bagChip
	}
	if t.Kind == "pen" {
		return g.tr("Tend enclosure", "Chăm chuồng"), dockUse
	}
	p := g.actionPrompt()
	enabled := g.plazaActionHint() != ""
	switch t.Kind {
	case "gate", "processor", "stall", "npc", "festival":
		enabled = true
	case "bed":
		enabled = g.state.Clock >= farm.Dusk
	case "plot":
		plot := g.state.Plots[t.Index]
		enabled = plot.Growth >= 1
		if !enabled && g.state.SelectedItem() == farm.Fertilizer && !plot.Fertilized && g.state.Inv[farm.Fertilizer] > 0 {
			return g.tr("Fertilize crop", "Bón phân"), dockUse
		}
	}
	if enabled {
		return strings.TrimPrefix(strings.TrimPrefix(p, "E   "), "A   "), dockUse
	}
	return p, 0
}

// A release outside the original control cancels the gesture.
func (g *Game) dockInput(i *input) bool {
	if g.menu != playing || !(i.click || i.release && (g.pressedButton == dockPause || g.pressedButton == dockUse)) {
		return false
	}
	hit := 0
	if g.pauseBox().contains(i.mx, i.my) {
		hit = dockPause
	}
	if g.useBox().contains(i.mx, i.my) {
		if _, id := g.dockAction(); id != 0 {
			if i.click {
				g.dockPressTarget, g.dockPressAction = g.nearTarget(), id
			}
			if g.nearTarget() == g.dockPressTarget && id == g.dockPressAction {
				hit = dockUse
			}
		}
	}
	if hit == 0 && i.click {
		return false
	}
	if !g.clickButton(*i, hit) {
		return true
	}
	if hit == dockPause {
		g.openPause()
		return true
	}
	_, id := g.dockAction()
	switch id {
	case bagChip:
		g.openBag()
	case 81:
		g.openActivity(true)
	case dockUse:
		i.interact = true
		i.release = false
		return false
	}
	return true
}

func bevel(s *ebiten.Image, x, y, w, h float64, c rgb) {
	fill(s, x+3, y, w-6, h, bark)
	fill(s, x, y+3, w, h-6, bark)
	fill(s, x+2, y+2, w-4, h-4, oak)
	fill(s, x+3, y+3, w-6, h-8, c)
	fill(s, x+5, y+3, w-10, 2, paper)
}
func (g *Game) dockButton(s *ebiten.Image, b box, id int, title, key string) {
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	c := paper
	if g.menu == playing && b.contains(g.dockX, g.dockY) {
		c = honey
		if g.pressedButton == id {
			y += 2
		}
	}
	if g.highContrast {
		c = white
	}
	bevel(s, x, y, w, h, c)
	if key != "" {
		kw := max(20., g.measure(key, 11)+10)
		fill(s, x+w-kw-6, y+5, kw, h-12, bark)
		g.center(s, x+w-kw/2-6, y+(h-15)/2, key, 11, paper)
		w -= kw + 4
	}
	g.fitLabel(s, x+10, y+(h-18)/2, w-18, title, 14, bark)
}

func (g *Game) drawDock(s *ebiten.Image, h float64) {
	x := float64(g.w / 2)
	bevel(s, x-257, h-68, 514, 63, honey)
	fill(s, x-250, h-62, 500, 50, bark)
	hovered := -1
	if g.menu == playing && !g.activePad {
		hovered = hitSlot(g.w, g.h, g.dockX, g.dockY)
	}
	name := g.item(g.state.SelectedItem())
	items := bag.Layout(&g.state)
	for n, b := range slots(g.w, g.h) {
		item := items[n]
		xx, yy := float64(b.x), float64(b.y)
		selected := g.state.Slot == n && g.state.ToolPin == 0
		c := paper
		if g.highContrast {
			c = white
		}
		if n == hovered {
			c = white
			name = g.item(item)
		}
		if selected {
			yy -= 5
			fill(s, xx-2, yy-2, 55, 52, maize)
			c = honey
		}
		bevel(s, xx, yy, 51, 48, c)
		if item == farm.Hands {
			drawGlove(s, xx+16, yy+9)
		} else if !g.countWorld(worldItem, g.itemImages.DrawSlot(s, item, xx+10, yy+6, g.highContrast)) {
			icon(s, xx+26, yy+22, item)
		}
		fill(s, xx+3, yy+3, 13, 14, bark)
		g.center(s, xx+9, yy+3, fmt.Sprint(n+1), 11, paper)
		if item > 0 && item < len(g.state.Inv) {
			qty := fmt.Sprint(g.state.Inv[item])
			w := max(16., g.measure(qty, 12)+6)
			fill(s, xx+49-w, yy+29, w, 16, deep)
			g.center(s, xx+49-w/2, yy+29, qty, 12, white)
		}
		if selected {
			fill(s, xx+10, yy+46, 31, 3, maize)
		}
	}
	b := g.useBox()
	label, id := g.dockAction()
	fill(s, x-252, h-105, 143, 29, deep)
	g.fitLabel(s, x-243, h-100, 125, name, 14, paper)
	if id != 0 {
		key := "E"
		if g.activePad {
			key = "A"
		}
		if id == bagChip {
			key = "I"
			if g.activePad {
				key = "Y"
			}
		}
		if id == 81 {
			key = "B"
			if g.activePad {
				key = "LB+B"
			}
		}
		g.dockButton(s, b, dockUse, label, key)
	} else {
		fill(s, x-105, h-105, 357, 29, deep)
		g.fitLabel(s, x-96, h-100, 339, label, 14, white)
	}
	if g.ttl > 0 {
		fill(s, x-252, h-138, 504, 29, deep)
		g.fitLabel(s, x-242, h-133, 484, g.notice, 14, maize)
	}
}

// Pixel glove for the empty slot, which has no item sheet.
func drawGlove(s *ebiten.Image, x, y float64) {
	for row, line := range []string{
		"    ##     ", "  ##..###  ", " #..#.#..# ", " #..#.#..##", " #..#.#..#.#", " #.......#.#",
		"##.........#", "#..#.......#", "#..........#", " #........# ", "  #......#  ", "  ########  ", "  #++++++#  ", "  ########  ",
	} {
		for col, ch := range line {
			if ch == ' ' {
				continue
			}
			c := bark
			if ch == '.' {
				c = white
			} else if ch == '+' {
				c = moss
			}
			fill(s, x+float64(col*2), y+float64(row*2), 2, 2, c)
		}
	}
}
