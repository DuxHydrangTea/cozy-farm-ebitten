package desktop

import (
	"cozyfarm.local/golang/internal/bedtime"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/focus"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
	"math"
)

type focusKeys struct{ open, tab, reverse, prev, next bool }
type focusPane struct {
	selector       focus.Selector
	painted, frame bool
	shown          farm.Target
}

func (g *Game) focusClear() { g.focus.painted = false; g.focus.frame = false; g.pressedButton = 0 }
func (g *Game) focusStart(reverse bool) {
	g.focus = focusPane{}
	d := 1
	if reverse {
		d = -1
	}
	if !g.focus.selector.Cycle(&g.state, d) {
		g.note(g.tr("Nothing in reach. Move closer to choose a target.", "Không có mục tiêu trong tầm. Hãy đến gần."))
		return
	}
	g.enter(focusPanel)
}
func (g *Game) focusClose()     { g.focus = focusPane{}; g.enter(playing) }
func (g *Game) focusOuter() box { w := min(438, g.w-32); return box{(g.w - w) / 2, g.h - 203, w, 80} }
func (g *Game) focusButton(k int) box {
	b := g.focusOuter()
	w := (b.w - 33) / 4
	return box{b.x + 9 + k*(w+5), b.y + 49, w, 24}
}
func (g *Game) focusUse() {
	v := &g.focus
	e, ok := v.selector.Chosen(&g.state)
	if !ok {
		g.focusClose()
		g.note(g.tr("That target is no longer in reach.", "Mục tiêu này không còn trong tầm."))
		return
	}
	if !v.painted || v.shown != e.Target {
		g.pressedButton = 0
		return
	}
	g.focusClose()
	g.action(e.Target.Kind, e.Target.Index, false, false) // Focus always executes exactly one selected target.
	if e.Target.Kind == "gate" {
		g.navRefresh()
	}
}
func (g *Game) focusInput(i input) error {
	if i.back || i.pause {
		g.focusClose()
		return nil
	}
	if i.save || i.load || i.openHealth || i.lang {
		g.focusClear()
		return nil
	}
	k := i.focus
	c := focus.Key(false, k.tab, k.reverse, k.prev, k.next, i.interact || i.ok)
	if i.click || i.release {
		if c != focus.Nothing || k.prev || k.next || k.tab || i.confirm || i.padHeld {
			g.focusClear()
			return nil
		}
		h := 0
		if g.focus.frame {
			for n := range 4 {
				if g.focusButton(n).contains(i.mx, i.my) {
					h = n + 1
					break
				}
			}
		}
		if !g.clickButton(i, h) {
			return nil
		}
		c = focus.Command(h)
	}
	switch c {
	case focus.Close:
		g.focusClose()
	case focus.Previous, focus.Next:
		n := 1
		if c == focus.Previous {
			n = -1
		}
		g.focusClear()
		if !g.focus.selector.Cycle(&g.state, n) {
			g.focusClose()
			g.note(g.tr("No targets in reach.", "Không có mục tiêu trong tầm."))
		}
	case focus.Use:
		if !i.mouseHold {
			g.focusUse()
		}
	}
	return nil
}
func (g *Game) focusTargetName(t farm.Target) string {
	switch t.Kind {
	case "plot":
		if t.Index >= 36 {
			return g.tr("Field soil", "Đất trồng")
		}
		return fmt.Sprintf("%s %d", g.tr("Plot", "Ô đất"), t.Index+1)
	case "bed":
		return g.tr("Farmhouse", "Nhà nông")
	case "processor":
		return g.tr("Workshop", "Xưởng chế biến")
	case "gate":
		return g.tr("Farm gate", "Cổng nông trại")
	case "festival":
		return g.tr("Festival bulletin", "Bảng lễ hội")
	case "npc":
		return town.Name(t.Index)
	case "stall":
		return g.counterTitle(t.Index)
	case "pen":
		if t.Index >= 1 && t.Index <= 5 {
			return g.tr([6]string{"", "Henhouse", "Duck pond", "Cow pasture", "Sheep pen", "Apiary"}[t.Index], [6]string{"", "Chuồng gà", "Ao vịt", "Đồng cỏ bò", "Chuồng cừu", "Trại ong"}[t.Index])
		}
	}
	return g.tr("Target", "Mục tiêu")
}
func (g *Game) focusPreview(t farm.Target) string {
	switch t.Kind {
	case "gate":
		if g.state.Area == farm.Town {
			return g.tr("Return to Farm", "Trở về nông trại")
		}
		return g.tr("Travel to Shop Town", "Đến phố chợ")
	case "bed":
		if g.state.Clock < farm.Dusk {
			return g.tr("Sleep is available after dusk", "Có thể ngủ sau hoàng hôn")
		}
		if g.state.Day >= farm.LastDay {
			return g.tr("Review the final day", "Xem lại ngày cuối")
		}
		if !bedtime.Forecast(&g.state).Required {
			return g.tr("Sleep and start the next day", "Đi ngủ và sang ngày mới")
		}
		return g.tr("Review before sleeping", "Xem lại trước khi ngủ")
	case "processor":
		return g.tr("Open the workshop", "Mở xưởng chế biến")
	case "npc":
		return g.tr("Talk to ", "Trò chuyện với ") + town.Name(t.Index)
	case "festival":
		return g.tr("Read the festival bulletin", "Đọc bảng lễ hội")
	case "stall":
		return g.tr("Open ", "Mở ") + g.counterTitle(t.Index)
	case "plot", "pen":
		// Evaluate the same single action on a detached value. Never alter a live
		// plot, herd, inventory or selected tool just to draw a description.
		clone := g.state
		item := g.state.SelectedItem()
		var result string
		if t.Kind == "plot" {
			result = clone.FieldWork(t.Index, item, false)
		} else {
			result = clone.WorkPen(t.Index, item, false)
		}
		if clone.Inv == g.state.Inv && clone.Plots == g.state.Plots && clone.Animals == g.state.Animals && clone.FieldCells == g.state.FieldCells {
			return g.localized(result)
		}
		if t.Kind == "plot" {
			if t.Index >= 0 && t.Index < len(g.state.Plots) {
				plot := g.state.Plots[t.Index]
				if plot.Crop > 0 {
					if plot.Growth >= 1 {
						return g.tr("Harvest ", "Thu hoạch ") + g.item(farm.Rule(plot.Crop).Produce)
					}
					if item == farm.Fertilizer {
						return g.tr("Fertilize this crop", "Bón phân cho cây này")
					}
				}
			}
			if c := farm.SeedCrop(item); c != 0 {
				return g.tr("Plant ", "Gieo ") + g.item(farm.Rule(c).Produce)
			}
		}
		for n := 1; n < len(clone.Inv); n++ {
			if clone.Inv[n] > g.state.Inv[n] {
				return g.tr("Collect ", "Thu ") + g.item(n)
			}
		}
		if t.Kind == "pen" {
			return g.tr("Feed one animal", "Cho một con ăn")
		}
		return g.localized(result)
	}
	return ""
}
func (g *Game) focusPaint() (focus.Entry, bool) {
	v := &g.focus
	e, valid := v.selector.Chosen(&g.state)
	v.frame = true
	v.painted = valid
	v.shown = e.Target
	return e, valid
}
func (g *Game) focusDraw(s *ebiten.Image) {
	v := &g.focus
	e, valid := g.focusPaint()
	if valid {
		p := g.camera.Screen(e.Point)
		c := maize
		if g.highContrast {
			c = white
		}
		for _, xy := range [][2]float64{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}} {
			x, y := p.X+xy[0]*13, p.Y+xy[1]*13
			stroke(s, x, y, x-xy[0]*7, y, 4, deep)
			stroke(s, x, y, x, y-xy[1]*7, 4, deep)
			stroke(s, x, y, x-xy[0]*7, y, 2, c)
			stroke(s, x, y, x, y-xy[1]*7, 2, c)
		}
	}
	b := g.focusOuter()
	x, y := float64(b.x), float64(b.y)
	fill(s, x, y, float64(b.w), float64(b.h), deep)
	border(s, x, y, float64(b.w), float64(b.h), 2, maize)
	title := g.tr("No longer in reach", "Ngoài tầm với")
	action := g.tr("Choose another target or close.", "Hãy chọn mục tiêu khác hoặc đóng.")
	if valid {
		l := focus.Candidates(&g.state)
		idx := v.selector.Index
		for n := 0; n < l.Count; n++ {
			if l.Items[n].Target == e.Target {
				idx = n
				break
			}
		}
		title = fmt.Sprintf("%s    %d/%d   ·   %s", g.tr("FOCUS", "CHỌN MỤC TIÊU"), idx+1, l.Count, g.focusTargetName(e.Target))
		action = g.focusPreview(e.Target)
	}
	g.fitLabel(s, x+12, y+5, float64(b.w-24), title, 15, maize)
	g.fitLabel(s, x+12, y+26, float64(b.w-24), action, 14, cream)
	texts := [4]string{g.tr("← Previous", "← Trước"), g.tr("Next →", "Sau →"), g.tr("E: use", "E: dùng"), g.tr("Esc: close", "Esc: đóng")}
	if g.activePad {
		texts = [4]string{g.tr("LB: prev", "LB: trước"), g.tr("RB: next", "RB: sau"), g.tr("A: use", "A: dùng"), g.tr("B: close", "B: đóng")}
	}
	for j, txt := range texts {
		p := g.focusButton(j)
		bg := track
		if j == 2 && valid {
			bg = maize
		}
		fill(s, float64(p.x), float64(p.y), float64(p.w), float64(p.h), bg)
		g.fitLabel(s, float64(p.x+5), float64(p.y+3), float64(p.w-10), txt, 13, deep)
	}
}
func (g *Game) setupFocusSmoke(scene string) error {
	if !g.opt.Smoke {
		return fmt.Errorf("isolated scene only")
	}
	p, q := g.state.PlotPos(0), g.state.PlotPos(1)
	g.state.Player = p.Add(q).Scale(.5)
	g.state.Clock = 167
	g.state.Slot = 1
	g.state.Plots[1] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	g.openFocusSmoke()
	if scene == "focus-next" {
		g.focus.selector.Cycle(&g.state, 1)
	}
	if scene == "focus-stale" {
		g.state.Player = world.GateFarm
	}
	if g.menu != focusPanel || math.IsNaN(g.state.Player.X) {
		return fmt.Errorf("focus fixture not reached")
	}
	return nil
}
func (g *Game) openFocusSmoke() { _ = g.step(input{slot: -1, focus: focusKeys{open: true}}) }
