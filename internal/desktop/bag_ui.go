package desktop

import (
	"fmt"
	"strings"

	"cozyfarm.local/golang/internal/bag"
	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2"
)

type bagStamp struct {
	item, count, slot, pin int
	layout                 [9]int
	finder                 bool
	query                  string
}
type bagView struct {
	item, chosen, bind                int
	finder, painted, neutral, pressed bool
	query                             bag.Input
	shown, press                      bagStamp
	notice                            string
}

const bagFinderPage = 7
const (
	bagExit = iota + 1
	bagFind
	bagChoose
	bagReset
	bagPrev
	bagNext
	bagBind
	bagBindPrev
	bagBindNext
	bagRow = 30
)

func (g *Game) openBag() {
	if g.menu != playing {
		return
	}
	g.enter(bagPanel)
	v := &g.bag
	v.finder = false
	v.query = ""
	v.chosen = 0
	v.item = max(1, min(farm.NumItems-1, v.item))
	v.bind = max(1, min(8, g.state.Slot))
	v.notice = ""
	g.bagClear()
}
func (g *Game) bagClear() {
	v := &g.bag
	v.painted = false
	v.neutral = false
	v.pressed = false
	g.pressedButton = 0
}
func (g *Game) bagFinder(on bool) {
	g.bag.finder = on
	g.bag.chosen = 0
	g.bag.query = ""
	g.bag.notice = ""
	g.bagClear()
}
func (g *Game) bagClose() {
	if g.bag.finder {
		g.bagFinder(false)
		return
	}
	g.bagClear()
	g.enter(playing)
}
func (g *Game) bagData() (hits []bag.Hit, from, n int) {
	v := &g.bag
	if v.finder {
		hits = bag.Search(&g.state, v.query.Value())
		v.chosen = max(0, min(v.chosen, len(hits)-1))
		from = max(0, min(v.chosen-5, len(hits)-bagFinderPage))
		return hits, from, min(bagFinderPage, len(hits)-from)
	}
	v.item = max(1, min(v.item, farm.NumItems-1))
	from = 1 + (v.item-1)/bag.Page*bag.Page
	return nil, from, min(bag.Page, farm.NumItems-from)
}
func (g *Game) bagWitness(h []bag.Hit) (w bagStamp) {
	v := g.bag
	w.finder = v.finder
	w.query = v.query.Value()
	w.slot = g.state.Slot
	w.pin = g.state.ToolPin
	w.layout = bag.Layout(&g.state)
	if v.finder {
		if v.chosen >= 0 && v.chosen < len(h) {
			w.item = h[v.chosen].Item
			w.count = h[v.chosen].Count
		}
	} else if v.item > 0 && v.item < farm.NumItems {
		w.item = v.item
		w.count = g.state.Inv[v.item]
	}
	return
}
func (g *Game) bagPaint() {
	h, _, _ := g.bagData()
	g.bag.shown = g.bagWitness(h)
	g.bag.painted = g.bag.neutral
}
func (g *Game) bagRect(hit int) box {
	x, y := g.w/2-350, 66
	v := &g.bag
	if hit >= bagRow {
		i := hit - bagRow
		if v.finder {
			return box{x + 25, y + 153 + 34*i, 650, 30}
		}
		return box{x + 25 + (i%2)*329, y + 99 + (i/2)*29, 321, 26}
	}
	switch hit {
	case bagExit:
		return box{x + 594, y + 18, 82, 31}
	case bagFind:
		if v.finder {
			return box{x + 583, y + 99, 91, 32}
		}
		return box{x + 422, y + 18, 161, 31}
	case bagChoose:
		if v.finder {
			return box{x + 424, y + 403, 249, 37}
		}
		return box{x + 463, y + 389, 211, 35}
	case bagReset:
		return box{x + 541, y + 436, 133, 28}
	case bagPrev:
		return box{x + 25, y + 59, 80, 27}
	case bagNext:
		return box{x + 251, y + 59, 80, 27}
	case bagBind:
		return box{x + 137, y + 436, 165, 28}
	case bagBindPrev:
		return box{x + 25, y + 436, 46, 28}
	case bagBindNext:
		return box{x + 78, y + 436, 46, 28}
	}
	return box{}
}
func (g *Game) bagHit(i input, n int) int {
	hs := []int{bagExit, bagFind, bagChoose}
	if !g.bag.finder {
		hs = append(hs, bagReset, bagPrev, bagNext, bagBind, bagBindPrev, bagBindNext)
	}
	for _, h := range hs {
		if g.bagRect(h).contains(i.mx, i.my) {
			return h
		}
	}
	for k := 0; k < n; k++ {
		if g.bagRect(bagRow+k).contains(i.mx, i.my) {
			return bagRow + k
		}
	}
	return 0
}
func (g *Game) bagInput(i input) error {
	v := &g.bag
	if i.back || i.pause {
		g.bagClose()
		return nil
	}
	if i.guide || i.z || i.save || i.load || i.lang {
		g.bagClear()
		return nil
	}
	if v.finder {
		// Consume text before global-looking keys: w/i/e/space/digits may all arrive
		// in the same input frame as their navigation/action bindings.
		if i.clearFind {
			v.query = ""
			v.chosen = 0
			g.bagClear()
			return nil
		}
		if i.erase || len(i.query) > 0 {
			was := v.query
			if i.erase {
				v.query = v.query.Back()
			}
			for _, r := range i.query {
				v.query = v.query.Add(r)
			}
			if v.query != was {
				v.chosen = 0
			}
			g.bagClear()
			return nil
		}
		if i.openBag && g.activePad {
			g.bagClose()
			return nil
		}
	} else {
		if i.openBag {
			g.bagClose()
			return nil
		}
		if i.find {
			g.bagFinder(true)
			return nil
		}
	}
	hs, from, n := g.bagData()
	hit := 0
	if i.click || i.release {
		mark := g.bagHit(i, n)
		if i.click {
			v.pressed = v.painted
			v.press = v.shown
		}
		if !g.clickButton(i, mark) {
			return nil
		}
		if mark == bagChoose || mark == bagBind || mark == bagReset {
			if !v.pressed || v.press != v.shown {
				g.bagClear()
				return nil
			}
		}
		hit = mark
	}
	if hit == bagExit {
		g.bagClose()
		return nil
	}
	if hit == bagFind {
		if v.finder {
			v.query = ""
			v.chosen = 0
			g.bagClear()
		} else {
			g.bagFinder(true)
		}
		return nil
	}
	if hit >= bagRow {
		if v.finder {
			v.chosen = from + hit - bagRow
		} else {
			v.item = from + hit - bagRow
		}
		g.bagClear()
		return nil
	}
	delta := flag(i.down) - flag(i.up)
	pages := flag(i.bagPageNext) - flag(i.bagPagePrev)
	if hit == bagNext {
		pages = 1
	}
	if hit == bagPrev {
		pages = -1
	}
	if v.finder {
		if i.bagHome || i.bagEnd || delta != 0 || pages != 0 || i.roll != 0 || i.up && i.down {
			if i.bagHome {
				v.chosen = 0
			} else if i.bagEnd {
				v.chosen = len(hs) - 1
			} else {
				v.chosen += delta + pages*bagFinderPage + i.roll
			}
			v.chosen = max(0, min(v.chosen, len(hs)-1))
			g.bagClear()
			return nil
		}
	} else {
		if hit == bagBindNext || hit == bagBindPrev || i.bulk && pages != 0 {
			if hit == bagBindNext {
				pages = 1
			} else if hit == bagBindPrev {
				pages = -1
			}
			v.bind = 1 + (v.bind-1+pages+8)%8
			g.bagClear()
			return nil
		}
		if i.bagHome || i.bagEnd || delta != 0 || i.bagLeft || i.bagRight || pages != 0 || i.roll != 0 || i.up && i.down {
			if i.bagHome {
				v.item = 1
			} else if i.bagEnd {
				v.item = farm.NumItems - 1
			} else if pages != 0 || i.roll != 0 {
				v.item = max(1, min(farm.NumItems-1, v.item+(pages+i.roll)*bag.Page))
			} else {
				v.item = bag.Grid(v.item, flag(i.bagRight)-flag(i.bagLeft), delta)
			}
			g.bagClear()
			return nil
		}
	}
	cmd := i.ok || i.interact || hit == bagChoose || hit == bagBind || hit == bagReset || !v.finder && (i.erase || i.bulk && i.slot >= 0)
	if !cmd {
		if !i.confirm && !i.padHeld && !i.mouseHold {
			v.neutral = true
		}
		return nil
	}
	if !v.painted || !v.neutral || g.bagWitness(hs) != v.shown {
		g.bagClear()
		return nil
	}
	if v.finder {
		if v.shown.item > 0 {
			v.item = v.shown.item
			g.bagFinder(false)
		}
		return nil
	}
	if hit == bagReset || i.erase {
		bag.Reset(&g.state)
		v.bind = 1
		v.notice = g.tr("Default hotbar restored.", "Đã khôi phục thanh công cụ mặc định.")
		g.bagClear()
		return nil
	}
	if hit == bagBind || i.bulk && (i.slot >= 0 || g.activePad && (i.ok || i.interact)) {
		slot := v.bind
		if i.slot >= 0 {
			slot = i.slot
		}
		if bag.Assign(&g.state, slot, v.item) {
			v.bind = slot
			v.notice = fmt.Sprintf(g.tr("Assigned to slot %d.", "Đã gán vào ô %d."), slot+1)
		} else {
			v.notice = g.tr("Choose a seed, feed crop or fertilizer and slot 2–9.", "Chọn hạt giống, thức ăn hoặc phân bón và ô 2–9.")
		}
		g.bagClear()
		return nil
	}
	if bag.Equip(&g.state, v.item) {
		g.note(g.tr("Tool equipped.", "Đã trang bị."))
		g.bagClose()
	} else {
		v.notice = g.tr("This item is for trade or crafting, not a tool.", "Vật phẩm này dùng để bán hoặc chế biến, không phải công cụ.")
		g.bagClear()
	}
	return nil
}
func flag(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (g *Game) bagItem(i int) string {
	if g.vi {
		return bag.Vietnamese(i)
	}
	return farm.ItemName(i)
}
func (g *Game) bagFamily(i int) string {
	switch bag.Category(i) {
	case bag.Seeds:
		return g.tr("Seeds", "Hạt giống")
	case bag.Crops:
		return g.tr("Harvest / feed", "Nông sản / thức ăn")
	case bag.Animal:
		return g.tr("Livestock goods", "Sản phẩm chăn nuôi")
	case bag.Crafted:
		return g.tr("Workshop goods", "Hàng chế biến")
	case bag.Supplies:
		return g.tr("Supplies / crop fertilizer", "Vật tư / phân bón cho cây")
	}
	return ""
}
func (g *Game) bagDraw(s *ebiten.Image) {
	g.bagPaint()
	v := &g.bag
	hs, from, n := g.bagData()
	x, y := float64(g.w/2-350), 66.
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{30, 40, 33, 145})
	fill(s, x+4, y+5, 700, 486, rgb{30, 42, 31, 150})
	fill(s, x, y, 700, 486, cream)
	border(s, x, y, 700, 486, 3, deep)
	fill(s, x+15, y+15, 4, 37, gold)
	btn := func(h int, caption string, selected bool) {
		r := g.bagRect(h)
		bg, fg := trackDark, deep
		if selected {
			bg, fg = deep, cream
		}
		fill(s, float64(r.x), float64(r.y), float64(r.w), float64(r.h), bg)
		g.fitLabel(s, float64(r.x+9), float64(r.y+(r.h-16)/2), float64(r.w-18), caption, 14, fg)
	}
	row := func(h, item, count int, chosen bool, finder bool) {
		r := g.bagRect(h)
		bg, fg := trackDark, deep
		if count == 0 {
			bg = rgb{231, 218, 185, 255}
		}
		if chosen {
			bg, fg = deep, cream
		}
		fill(s, float64(r.x), float64(r.y), float64(r.w), float64(r.h), bg)
		title := g.bagItem(item)
		if !finder && g.state.SelectedItem() == item {
			title = "• " + title
		}
		ix, iy := float64(r.x+9), float64(r.y+(r.h-16)/2)
		aw := float64(r.w - 80)
		gap := g.itemImages.Caption(s, item, ix, iy, g.measure(title, 15), aw, g.highContrast)
		g.fitLabel(s, ix+gap, iy, aw-gap, title, 15, fg)
		g.label(s, float64(r.x+r.w-40), float64(r.y+(r.h-16)/2), fmt.Sprintf("%d", count), 14, fg)
	}
	g.label(s, x+28, y+12, g.tr("FARM  /  INVENTORY", "NÔNG TRẠI  /  TÚI ĐỒ"), 11, wood)
	btn(bagExit, g.tr("Back", "Quay lại"), false)
	if v.finder {
		g.label(s, x+28, y+29, g.tr("Bag Finder", "Tìm trong túi"), 23, deep)
		g.fitLabel(s, x+26, y+67, 645, g.tr("Try: seeds wheat  |  crops min 3  |  crafted max 2", "Ví dụ: hạt giống lúa  |  nông sản ít nhất 3  |  chế biến tối đa 2"), 14, wood)
		fill(s, x+25, y+98, 650, 35, deep)
		q := v.query.Value()
		if q == "" {
			q = g.tr("Type to search in English or Vietnamese", "Gõ từ khóa tiếng Việt hoặc tiếng Anh")
		}
		g.fitLabel(s, x+35, y+107, 539, q, 15, cream)
		btn(bagFind, g.tr("Clear", "Xóa"), false)
		if n == 0 {
			g.fitLabel(s, x+33, y+183, 630, g.tr("No matching items in your bag.", "Không có vật phẩm phù hợp trong túi."), 18, wood)
		}
		for j := 0; j < n; j++ {
			h := hs[from+j]
			row(bagRow+j, h.Item, h.Count, v.chosen == from+j, true)
		}
		if n > 0 {
			g.label(s, x+27, y+413, fmt.Sprintf(g.tr("%d matching items", "%d vật phẩm phù hợp"), len(hs)), 14, wood)
			btn(bagChoose, g.tr("Show in Satchel", "Xem trong túi đồ"), true)
		}
		copy := g.tr("Up/Down: navigate    Enter: highlight    Esc: back", "Lên/xuống: di chuyển    Enter: xem    Esc: quay lại")
		if g.activePad {
			copy = g.tr("D-pad: navigate    A: highlight    LB: clear    B: back", "D-pad: di chuyển    A: xem    LB: xóa    B: quay lại")
		}
		g.fitLabel(s, x+26, y+455, 647, copy, 13, wood)
		return
	}
	g.label(s, x+28, y+29, g.tr("Farm Satchel", "Túi đồ nông trại"), 23, deep)
	search := g.tr("Find / F", "Tìm / F")
	if g.activePad {
		search = g.tr("Find / X", "Tìm / X")
	}
	btn(bagFind, search, true)
	btn(bagPrev, g.tr("Prev", "Trước"), false)
	btn(bagNext, g.tr("Next", "Tiếp"), false)
	g.label(s, x+130, y+63, fmt.Sprintf(g.tr("Page %d / 2", "Trang %d / 2"), (from-1)/bag.Page+1), 15, wood)
	for j := 0; j < n; j++ {
		i := from + j
		row(bagRow+j, i, g.state.Inv[i], i == v.item, false)
	}
	item := v.item
	clue := g.bagFamily(item)
	if c := farm.SeedCrop(item); c != 0 {
		r := farm.Rule(c)
		if r.Season < 0 {
			clue = g.tr("Can be planted in any season", "Có thể gieo mọi mùa")
		} else {
			names := []string{g.tr("spring", "Mùa xuân"), g.tr("summer", "Mùa hè"), g.tr("autumn", "Mùa thu"), g.tr("winter", "Mùa đông")}
			clue = fmt.Sprintf(g.tr("Plant in %s · Farm level %d", "Gieo vào %s · Trang trại cấp %d"), names[r.Season], r.Level)
		}
	}
	g.fitLabel(s, x+26, y+343, 646, g.bagItem(item)+"  ·  "+clue, 17, deep)
	assigned := []string{}
	for i, x := range bag.Layout(&g.state) {
		if x == item {
			assigned = append(assigned, fmt.Sprint(i+1))
		}
	}
	if len(assigned) > 0 {
		g.fitLabel(s, x+27, y+372, 620, g.tr("Hotbar slots: ", "Ô thanh công cụ: ")+strings.Join(assigned, ", "), 13, wood)
	}
	if bag.Eligible(item) {
		btn(bagChoose, g.tr("Equip", "Trang bị"), true)
	}
	help := g.tr("Shift+2–9: assign    Enter: equip    F: finder", "Shift+2–9: gán    Enter: trang bị    F: tìm")
	if g.activePad {
		help = g.tr("D-pad: move    A: equip    RT+A: assign    X: find", "D-pad: di chuyển    A: trang bị    RT+A: gán    X: tìm")
	}
	if v.notice != "" {
		help = v.notice
	}
	g.fitLabel(s, x+27, y+399, 425, help, 13, wood)
	btn(bagBindPrev, "‹", false)
	btn(bagBindNext, "›", false)
	btn(bagBind, fmt.Sprintf(g.tr("Assign to slot %d", "Gán vào ô %d"), v.bind+1), bag.Eligible(item))
	btn(bagReset, g.tr("Reset hotbar", "Đặt lại thanh"), false)
}
func (g *Game) setupBagSmoke(scene string) error {
	if scene != "bag" && scene != "inventory" {
		return fmt.Errorf("unknown Satchel scene %q", scene)
	}
	g.state.Inv[farm.Wheat] = 8
	g.state.Inv[farm.Berry] = 3
	g.state.Inv[farm.Egg] = 2
	g.state.Inv[farm.SunflowerSeed] = 4
	g.state.Inv[farm.SnowTurnipSeed] = 1
	g.state.Stash[farm.Cheese] = 15
	if err := g.step(input{slot: -1, openBag: true}); err != nil {
		return err
	}
	if g.menu != bagPanel {
		return fmt.Errorf("Satchel entry failed")
	}
	if scene == "inventory" {
		g.bag.item = farm.SunflowerSeed
		return nil
	}
	if err := g.step(input{slot: -1, find: true}); err != nil {
		return err
	}
	if err := g.step(input{slot: -1, query: []rune("hạt giống min 4")}); err != nil {
		return err
	}
	if !g.bag.finder || len(bag.Search(&g.state, g.bag.query.Value())) != 2 {
		return fmt.Errorf("synthetic Finder expected two seed stacks")
	}
	return nil
}
