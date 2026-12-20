package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/favors"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

const (
	favorStory = 161 + iota
	favorOne
	favorTwo
)

type favorsView struct {
	ref                   favors.Ref
	story, painted, reach bool
	shown                 [2]favors.Ref
	press                 [2]favors.Ref
	pressed               int
}

func favorPin(r favors.Ref) nav.Pin {
	if !r.Set || r.NPC < 0 || r.NPC > 1 {
		return nav.Pin{}
	}
	return nav.Pin{Place: nav.Mira + nav.Place(r.NPC), Exact: farm.Target{Kind: "favor", Index: r.Slot}}
}
func (g *Game) openFavorNeighbor() { g.favor.story = false; g.favorClear() }
func (g *Game) favorClear() {
	v := &g.favor
	v.painted, v.reach = false, false
	v.pressed = 0
	if g.pressedButton >= favorStory && g.pressedButton <= favorTwo {
		g.pressedButton = 0
	}
}
func (g *Game) favorView() (v favors.View, ok bool) {
	ref := g.favor.ref
	if !ref.Set || g.navView.guide.Pin != favorPin(ref) {
		return
	}
	return ref.Resolve(&g.state)
}
func (g *Game) trackedSubject() int {
	if _, ok := g.favorView(); !ok {
		return -1
	}
	return g.favor.ref.PhotoSubject(&g.state)
}
func (g *Game) favorSync() {
	ref := g.favor.ref
	if !ref.Set {
		return
	}
	if _, ok := g.favorView(); ok {
		return
	}
	if g.navView.guide.Pin == favorPin(ref) {
		g.navView.guide.SetPin(nav.Pin{})
	}
	g.favor.ref = favors.Ref{}
}
func (g *Game) favorSelection() (out [2]favors.Ref, reachable bool) {
	npc := g.questsView.npc
	if g.menu != neighbor || !g.questsView.open || npc != g.neighborIndex {
		return
	}
	t := g.nearTarget()
	if t.Kind != "npc" || t.Index != npc {
		return
	}
	reachable = true
	for i := range out {
		out[i], _ = favors.Track(&g.state, npc, i)
	}
	return
}
func (g *Game) favorPaint() {
	g.favor.shown, g.favor.reach = g.favorSelection()
	g.favor.painted = true
}
func (g *Game) favorToggle(slot int) {
	v := &g.favor
	if v.story || !v.painted || !v.reach || slot < 0 || slot > 1 {
		return
	}
	rows, near := g.favorSelection()
	if !near || !rows[slot].Set || v.shown[slot] != rows[slot] {
		g.favorClear()
		return
	}
	g.favorSync()
	if v.ref == rows[slot] {
		if g.navView.guide.Pin == favorPin(v.ref) {
			g.navView.guide.SetPin(nav.Pin{})
		}
		v.ref = favors.Ref{}
	} else {
		v.ref = rows[slot]
		g.navView.guide.SetPin(favorPin(v.ref))
		g.navView.focus = g.navView.guide.Pin.Place
	}
	g.questClear()
	g.favorClear()
}
func (g *Game) favorBox(b questLayout, id int) box {
	x, y := b.panel.x, b.panel.y
	switch id {
	case favorStory:
		return box{x + 424, y + 19, 154, 33}
	case favorOne:
		return box{x + 24, y + 248, 135, 31}
	case favorTwo:
		return box{x + 170, y + 248, 135, 31}
	}
	return box{}
}
func (g *Game) favorInput(i input) bool {
	v := &g.favor
	if i.openStories {
		if !i.trackFavor && !i.click && !i.release && !i.mouseHold {
			v.story = !v.story
			g.questClear()
			g.favorClear()
		}
		return true
	}
	if i.trackFavor {
		// Tracking owns the entire frame, even if accept/deliver was also pressed.
		if !i.click && !i.release && !i.mouseHold && !i.up && !i.down && !i.nav && i.roll == 0 {
			g.favorToggle(g.questsView.row)
		}
		return true
	}
	if i.click || i.release {
		b := questBoxes(g.w)
		mark := 0
		for _, h := range [...]int{favorStory, favorOne, favorTwo} {
			if (h == favorStory || !v.story) && g.favorBox(b, h).contains(i.mx, i.my) {
				mark = h
				break
			}
		}
		if v.story && v.pressed == 0 && mark == 0 && b.back.contains(i.mx, i.my) {
			return false
		}
		if mark != 0 || v.pressed != 0 {
			if i.ok || i.interact || i.click && i.release {
				g.favorClear()
				g.questClear()
				return true
			}
			if i.click {
				v.pressed = mark
				v.press = v.shown
				_ = g.clickButton(i, mark)
				return true
			}
			previous := v.pressed
			v.pressed = 0
			if !g.clickButton(i, mark) || previous != mark {
				return true
			}
			if mark == favorStory {
				v.story = !v.story
				g.questClear()
				g.favorClear()
			} else if v.press[mark-favorOne] == v.shown[mark-favorOne] {
				g.favorToggle(mark - favorOne)
			}
			return true
		}
	}
	return v.story
}
func (g *Game) favorDraw(s *ebiten.Image, b questLayout) bool {
	g.favorSync()
	g.favorPaint()
	v := &g.favor
	x, y := float64(b.panel.x), float64(b.panel.y)
	btn := func(id int, title string, active bool) {
		r := g.favorBox(b, id)
		bg, fg := trackDark, deep
		if active {
			bg, fg = deep, cream
		}
		fill(s, float64(r.x), float64(r.y), float64(r.w), float64(r.h), bg)
		g.fitLabel(s, float64(r.x+8), float64(r.y+(r.h-16)/2), float64(r.w-16), title, 14, fg)
	}
	if v.story {
		title := g.tr("H: Requests", "H: Đơn hàng")
		if g.activePad {
			title = g.tr("LB: Requests", "LB: Đơn hàng")
		}
		btn(favorStory, title, true)
		if rows, ok := favors.Stories(g.questsView.npc); ok {
			for i, row := range rows {
				h := y + 94 + float64(i*91)
				t, b := row.Copy(g.vi)
				fill(s, x+23, h, 658, 76, trackDark)
				g.fitLabel(s, x+36, h+10, 626, t, 20, deep)
				g.fitLabel(s, x+36, h+42, 626, b, 16, deep)
			}
		}
		g.fitLabel(s, x+24, y+297, 657, g.tr("Just stories. Items and requests do not change.", "Chỉ kể chuyện. Vật phẩm và đơn hàng không thay đổi."), 16, wood)
		h := g.tr("H: Requests  ·  Esc: Close", "H: Đơn hàng  ·  Esc: Đóng")
		if g.activePad {
			h = g.tr("LB: Requests  ·  B: Close", "LB: Đơn hàng  ·  B: Đóng")
		}
		g.fitLabel(s, x+24, y+345, 657, h, 14, deep)
		return true
	}
	title := g.tr("H: Stories", "H: Chuyện phố")
	if g.activePad {
		title = g.tr("LB: Stories", "LB: Chuyện phố")
	}
	btn(favorStory, title, true)
	for i := 0; i < 2; i++ {
		r := v.shown[i]
		txt := fmt.Sprintf(g.tr("Track #%d", "Theo dõi %d"), i+1)
		if r.Set && r == v.ref {
			txt = fmt.Sprintf(g.tr("Untrack #%d", "Bỏ theo dõi %d"), i+1)
		}
		btn(favorOne+i, txt, r.Set)
	}
	key := g.tr("P: Track selected active request", "P: Theo dõi đơn đang chọn")
	if g.activePad {
		key = g.tr("RB: Track selected active request", "RB: Theo dõi đơn đang chọn")
	}
	g.fitLabel(s, x+24, y+281, 307, key, 13, wood)
	return false
}
func (g *Game) favorLine(v favors.View) string {
	when := fmt.Sprintf(g.tr("Day %d", "Ngày %d"), v.Due)
	if v.Due == g.state.Day {
		when = g.tr("Today", "Hôm nay")
	}
	leader := town.Name(v.NPC) + "  ·  " + when + ": "
	switch v.Delivery {
	case quests.PouchFull:
		return leader + fmt.Sprintf(g.tr("free %d coin space", "cần chỗ cho %d xu"), v.CoinSpace)
	case quests.Ready:
		if v.Farm {
			return leader + g.tr("ready, via east gate", "đủ đồ, qua cổng đông")
		}
		return leader + g.tr("ready to deliver", "có thể giao")
	case quests.BagShort:
		name := g.item(v.Record.Item)
		if v.InChest == v.Missing {
			return leader + fmt.Sprintf(g.tr("collect %d %s from farm chest", "lấy %d %s ở rương nhà"), v.Missing, name)
		}
		if v.InChest > 0 {
			return leader + fmt.Sprintf(g.tr("need %d %s (%d in chest)", "thiếu %d %s (%d ở rương)"), v.Missing, name, v.InChest)
		}
		return leader + fmt.Sprintf(g.tr("need %d %s", "thiếu %d %s"), v.Missing, name)
	}
	return ""
}
func (g *Game) favorHUD(s *ebiten.Image) {
	if g.menu != playing {
		return
	}
	v, ok := g.favorView()
	if !ok {
		return
	}
	width := min(520, g.w-286)
	x, y := float64(g.w/2-width/2), 64.
	color, ink := deep, cream
	if g.highContrast {
		color, ink = rgb{15, 18, 16, 255}, white
	}
	fill(s, x, y, float64(width), 26, color)
	g.fitLabel(s, x+8, y+5, float64(width-16), g.favorLine(v), 13, ink)
}
func (g *Game) setupFavorSmoke(story bool) error {
	g.state.Day = 2
	g.state.Clock = 140
	g.state.Area = farm.Town
	p := town.Positions(g.state.Day, g.state.Clock)[0]
	g.state.Player = world.Vec{X: p.X, Y: p.Y + 20}
	g.state.Quests.Refresh(g.state.Day, g.state.Level)
	if err := g.step(input{slot: -1, interact: true}); err != nil {
		return err
	}
	if g.menu != neighbor || g.questsView.npc != 0 {
		return fmt.Errorf("Mira entry failed")
	}
	if story {
		if e := g.step(input{slot: -1, openStories: true}); e != nil {
			return e
		}
		if !g.favor.story {
			return fmt.Errorf("Stories entry failed")
		}
		return nil
	}
	g.questPaint()
	if err := g.step(input{slot: -1, ok: true}); err != nil {
		return err
	}
	g.favorPaint()
	if err := g.step(input{slot: -1, trackFavor: true}); err != nil {
		return err
	}
	if g.trackedSubject() != 0 {
		return fmt.Errorf("tracking accepted Mira order failed")
	}
	if err := g.step(input{slot: -1, back: true}); err != nil {
		return err
	}
	return nil
}
