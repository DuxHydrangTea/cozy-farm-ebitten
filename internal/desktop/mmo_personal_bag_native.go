//go:build !js

package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// I is a presentation-only view of the verified farm snapshot. Reuse the
// shipping modal exclusion so movement, auto recovery, focus, and command
// gates continue to protect both screens. Never run an offline inventory mutator.
type mmoPersonalBagUI struct {
	open      bool
	tab, page int
	selected  mmoBagEntry
}

type mmoBagEntry struct {
	quick r.QuickItemID
	item  r.FarmItem
}

const (
	mmoBagPersonal = iota
	mmoBagProduce
	mmoBagWarehouse
)
const mmoBagPageSize = 20

var mmoBagTabs = [3]box{{110, 157, 215, 43}, {335, 157, 215, 43}, {560, 157, 215, 43}}
var mmoBagClose = box{1068, 104, 100, 40}
var mmoBagShipping = box{875, 104, 180, 40}
var mmoBagPrev = box{110, 573, 145, 42}
var mmoBagNext = box{630, 573, 145, 42}
var mmoBagWarehouseOpen = box{806, 521, 352, 46}

func mmoBagCell(i int) box { return box{110 + (i%5)*133, 218 + (i/5)*85, 123, 75} }

func mmoBagItems(s *r.State, tab int) []mmoBagEntry {
	if s == nil {
		return nil
	}
	var out []mmoBagEntry
	if tab == mmoBagPersonal {
		add := func(id r.QuickItemID) {
			if id.Quantity(s) > 0 {
				out = append(out, mmoBagEntry{quick: id, item: -1})
			}
		}
		add(r.QuickMaterials)
		for _, k := range []r.Kind{r.Fence, r.Gate, r.Bloom} {
			add(r.QuickConstruction(k))
		}
		for _, k := range r.Buildable {
			if k != r.Fence && k != r.Gate && k != r.Bloom {
				add(r.QuickConstruction(k))
			}
		}
		return out
	}
	for i := r.FarmItem(0); i < r.FarmItemCount; i++ {
		if !i.Valid() {
			continue
		}
		n := s.BagQty(i)
		if tab == mmoBagWarehouse {
			n = s.WarehouseQty(i)
		}
		if n > 0 {
			out = append(out, mmoBagEntry{item: i})
		}
	}
	return out
}
func (a mmoBagEntry) quantity(s *r.State, tab int) int {
	if a.quick != r.QuickEmpty {
		return a.quick.Quantity(s)
	}
	if !a.item.Valid() {
		return 0
	}
	if tab == mmoBagWarehouse {
		return s.WarehouseQty(a.item)
	}
	return s.BagQty(a.item)
}
func (a mmoBagEntry) name() string {
	if a.quick != r.QuickEmpty {
		return riverInvName(a.quick)
	}
	return a.item.Name()
}
func (g *mmoShell) openMMOPersonalBag() {
	g.shipping = mmoShippingUI{open: true, item: -1, count: 1, bag: mmoPersonalBagUI{open: true, selected: mmoBagEntry{item: -1}}}
	g.notice = ""
	g.selectMMOBagTab(mmoBagPersonal)
}
func (g *mmoShell) selectMMOBagTab(tab int) {
	b := &g.shipping.bag
	b.tab, b.page, b.selected = tab, 0, mmoBagEntry{item: -1}
	items := mmoBagItems(g.preview.s, tab)
	if len(items) > 0 {
		b.selected = items[0]
	}
	g.notice = ""
}
func mmoBagWarehouseTarget(v mmoFarmActionView) (mmoProductiveTarget, bool) {
	if v.state == nil {
		return mmoProductiveTarget{}, false
	}
	best := 25.*25. + 1
	var target mmoProductiveTarget
	ok := false
	for i, o := range v.state.Objects {
		if o.Kind != r.Shed {
			continue
		}
		d := world.Dist2(o.Door().Center(), v.position)
		if d >= best {
			continue
		}
		t, valid := mmoProductiveRef(v.state, i)
		if !valid {
			continue
		}
		if _, _, valid = mmoProductiveResolve(v, t); valid {
			target, best, ok = t, d, true
		}
	}
	return target, ok
}
func (g *mmoShell) openMMOWarehouseFromBag() bool {
	if !g.shipping.bag.open || !g.loaded.Farm.ModeCommandsBound || g.shipLocked() {
		return false
	}
	v, ok := g.plainFarmView()
	if !ok {
		g.notice = "Chờ server xác nhận đã dừng."
		return false
	}
	target, ok := mmoBagWarehouseTarget(v)
	if !ok {
		g.notice = "Đến gần cửa kho rồi mở lại."
		return false
	}
	model, ok := mmoProductiveRead(v, target)
	if !ok {
		return false
	}
	// Transfer to the existing server-authoritative service, not a local
	// transfer or a new permission route. Keep modal stop without a gap.
	g.shipping = mmoShippingUI{}
	g.productive = mmoProductiveUI{open: true, target: target, model: model,
		selection: mmoFarmServiceSelectionDefault(model.state, target.kind, model.service)}
	g.notice = ""
	return true
}
func (g *mmoShell) updateMMOPersonalBag(x, y int, click, esc, bagTap, f2Tap bool) bool {
	if esc || bagTap || click && mmoBagClose.contains(x, y) {
		g.closeMMOShipping()
		return true
	}
	if g.commands.retry != nil {
		g.closeMMOShipping()
		return true
	}
	if f2Tap || click && (mmoBagShipping.contains(x, y) || mmoInventoryBox.contains(x, y)) {
		g.openMMOShipping()
		return true
	}
	if !click {
		return true
	}
	b := &g.shipping.bag
	for i, area := range mmoBagTabs {
		if area.contains(x, y) {
			g.selectMMOBagTab(i)
			return true
		}
	}
	items := mmoBagItems(g.preview.s, b.tab)
	pages := max(1, (len(items)+mmoBagPageSize-1)/mmoBagPageSize)
	b.page = min(b.page, pages-1)
	if mmoBagPrev.contains(x, y) {
		b.page = max(0, b.page-1)
		return true
	}
	if mmoBagNext.contains(x, y) {
		b.page = min(pages-1, b.page+1)
		return true
	}
	if b.tab == mmoBagWarehouse && mmoBagWarehouseOpen.contains(x, y) {
		g.openMMOWarehouseFromBag()
		return true
	}
	for i := 0; i < mmoBagPageSize; i++ {
		at := b.page*mmoBagPageSize + i
		if at < len(items) && mmoBagCell(i).contains(x, y) {
			b.selected = items[at]
			g.notice = ""
			return true
		}
	}
	return true
}
func (g *mmoShell) drawMMOBagIcon(dst *e.Image, a mmoBagEntry, area box) {
	if a.quick != r.QuickEmpty {
		g.preview.riverInvIcon(dst, a.quick, area)
	} else if a.item.Valid() {
		g.preview.farmIcon(dst, a.item, float64(area.x+area.w/2), float64(area.y+area.h/2))
	}
}
func (g *mmoShell) drawMMOPersonalBag(dst *e.Image) {
	b := g.shipping.bag
	s := g.preview.s
	items := mmoBagItems(s, b.tab)
	pages := max(1, (len(items)+mmoBagPageSize-1)/mmoBagPageSize)
	page := min(b.page, pages-1)
	fill(dst, 0, 0, 1280, 720, rgb{10, 24, 18, 185})
	mocLaDraw(dst, "panel_paper", box{88, 88, 1104, 554})
	mocLaDraw(dst, "panel_forest", box{100, 100, 1080, 48})
	g.ui.label(dst, 116, 107, "VẬT PHẨM", 27, mocLaCream)
	g.drawShipButton(dst, mmoBagShipping, "F2 · Giao hàng", true, false)
	g.drawShipButton(dst, mmoBagClose, "Đóng", true, false)
	for i, area := range mmoBagTabs {
		g.drawShipButton(dst, area, []string{"Túi cá nhân", "Túi nông sản", "Kho nông trại"}[i], true, b.tab == i)
	}
	for i := 0; i < mmoBagPageSize; i++ {
		area := mmoBagCell(i)
		at := page*mmoBagPageSize + i
		sprite := "slot_normal"
		if at < len(items) && items[at] == b.selected {
			sprite = "slot_selected"
		}
		mocLaDrawScale(dst, sprite, area, 1)
		if at >= len(items) {
			continue
		}
		a := items[at]
		g.drawMMOBagIcon(dst, a, box{area.x + 8, area.y + 6, area.w - 16, 45})
		g.ui.fitLabel(dst, float64(area.x+6), float64(area.y+51), float64(area.w-12), fmt.Sprintf("%s · %d", a.name(), a.quantity(s, b.tab)), 15, mocLaInk)
	}
	g.drawShipButton(dst, mmoBagPrev, "Trang trước", page > 0, false)
	g.drawShipButton(dst, mmoBagNext, "Trang sau", page+1 < pages, false)
	g.ui.center(dst, 442, 581, fmt.Sprintf("%d / %d · %d loại", page+1, pages, len(items)), 19, mocLaInk)
	mocLaDraw(dst, "panel_tooltip", box{790, 157, 380, 468})
	g.ui.label(dst, 808, 173, "CHI TIẾT VẬT PHẨM", 18, mocLaInk)
	if n := b.selected.quantity(s, b.tab); n > 0 {
		g.drawMMOBagIcon(dst, b.selected, box{808, 212, 56, 62})
		g.ui.fitLabel(dst, 877, 216, 275, b.selected.name(), 23, mocLaInk)
		g.ui.fitLabel(dst, 877, 247, 275, fmt.Sprintf("Số lượng: %d", n), 20, mocLaInk)
	} else {
		g.ui.label(dst, 808, 224, "Chưa chọn vật phẩm", 21, mocLaInk)
	}
	switch b.tab {
	case mmoBagPersonal:
		g.ui.fitLabel(dst, 808, 304, 344, "Vật liệu và công trình đang sở hữu.", 19, mocLaInk)
		g.ui.fitLabel(dst, 808, 341, 344, "B · Mở xây dựng để đặt công trình.", 18, mocLaMuted)
	case mmoBagProduce:
		g.ui.fitLabel(dst, 808, 304, 344, fmt.Sprintf("Ô túi: %d / %d", s.UsedBagSlots(), r.BagSlots), 20, mocLaInk)
		g.ui.fitLabel(dst, 808, 341, 344, "F2 · Giao hàng từ túi nông sản.", 18, mocLaMuted)
	case mmoBagWarehouse:
		v := s.WarehouseView(-1)
		g.ui.fitLabel(dst, 808, 304, 344, fmt.Sprintf("Kho chung: %d / %d ô", v.Used, v.Capacity), 20, mocLaInk)
		g.ui.fitLabel(dst, 808, 341, 344, fmt.Sprintf("%d kho · %d ô trống", v.Placed, v.Free), 18, mocLaMuted)
		g.ui.fitLabel(dst, 808, 383, 344, "Đến cửa kho rồi chọn Mở kho.", 18, mocLaMuted)
		g.drawShipButton(dst, mmoBagWarehouseOpen, "Mở kho · Cất / Lấy", g.loaded.Farm.ModeCommandsBound && !g.shipLocked(), false)
	}
	g.ui.fitLabel(dst, 808, 462, 344, "Dữ liệu từ server · Không sửa tại máy.", 17, mocLaMuted)
	g.ui.fitLabel(dst, 808, 582, 344, g.notice, 16, mocLaInk)
}
