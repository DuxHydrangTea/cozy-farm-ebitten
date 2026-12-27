package desktop

import (
	"fmt"
	"slices"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const (
	riverCropPickerCols = 5
	riverCropPageSize   = 20
)

var seedPagePrev = box{108, 470, 150, 40}
var seedPageNext = box{1017, 470, 160, 40}

var riverCropClose = box{1002, 82, 163, 40}

func riverCropBox(i int) box {
	i %= riverCropPageSize
	return box{107 + i%riverCropPickerCols*214, 146 + i/riverCropPickerCols*79, 210, 70}
}

func riverCropPickerTap() bool {
	if inpututil.IsKeyJustPressed(e.KeyG) {
		return true
	}
	for _, id := range e.AppendGamepadIDs(nil) {
		if e.IsStandardGamepadLayoutAvailable(id) && inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonRightStick) {
			return true
		}
	}
	return false
}

func (g *riverGame) tryOpenCropPicker(requested bool) bool {
	if !requested || g.help || g.build || g.mapOpen || g.inv.open ||
		g.farmPanel.open || g.cropPicker || g.cropReview != nil ||
		g.held != 0 || g.swing != nil || g.moving >= 0 {
		return false
	}
	g.openCropPicker()
	return true
}

func (g *riverGame) openCropPicker() {
	g.miningFeel.settle()
	g.cropTarget = 0
	g.cropPicker = true
	g.cropFocus = max(0, slices.Index(r.Crops(), g.s.SelectedCrop))
	g.pointer, g.mouseWorld, g.held, g.pressedHUD, g.armedHUD = false, false, 0, 0, 0
}

func (g *riverGame) closeCropPicker() {
	g.cropPicker = false
}

func (g *riverGame) confirmRiverCrop(index int) {
	crops := r.Crops()
	if !g.cropPicker || index < 0 || index >= len(crops) {
		return
	}
	crop := crops[index]
	if g.s.BagQty(r.SeedItem(crop)) == 0 {
		g.closeCropPicker()
		// Browse the existing shop without changing the selected field tool,
		// the chosen seed, or the player's stock and wallet.
		g.openFarmPanel(farmShop, -1)
		p := &g.farmPanel
		p.pick, p.page, p.focus = crop, index/8, fCell+index%8
		p.message = "Hết hạt " + crop.Name() + " · Xem đường đến tiệm giống trong phố."
		if hint := riverSeedRecoveryHint(g.s); hint != "" {
			p.message = hint
		}
		return
	}
	if g.equipSeedItem(crop, g.cropTarget) {
		g.closeCropPicker()
	}
}

// Page identity follows the absolute crop index, not a second saved cursor.
// D-pad Down/Up can cross page boundaries. PgUp/PgDn, the mouse
// wheel, and click controls all use this mapping.
func (g *riverGame) seedPageBounds() (int, int) {
	first := (g.cropFocus / riverCropPageSize) * riverCropPageSize
	return first, min(len(r.Crops()), first+riverCropPageSize)
}
func (g *riverGame) seedPage(delta int) bool {
	first, _ := g.seedPageBounds()
	next := first + delta*riverCropPageSize
	if next < 0 || next >= len(r.Crops()) {
		return false
	}
	g.cropFocus = next
	return true
}
func (g *riverGame) cropPickerClick(mx, my int) bool {
	if riverCropClose.contains(mx, my) {
		g.closeCropPicker()
		return true
	}
	if seedPagePrev.contains(mx, my) {
		g.seedPage(-1)
		return true
	}
	if seedPageNext.contains(mx, my) {
		g.seedPage(1)
		return true
	}
	for i, slot := range seedDestinations {
		if seedDestinationBox(i).contains(mx, my) {
			g.cropTarget = slot
			return true
		}
	}
	first, end := g.seedPageBounds()
	for i := first; i < end; i++ {
		if riverCropBox(i).contains(mx, my) {
			g.cropFocus = i
			g.confirmRiverCrop(i)
			return true
		}
	}
	return false
}

func (g *riverGame) cropPickerInput() {
	crops := r.Crops()
	key := inpututil.IsKeyJustPressed
	tap := func(k e.Key, b e.StandardGamepadButton) bool {
		if key(k) {
			return true
		}
		for _, id := range e.AppendGamepadIDs(nil) {
			if e.IsStandardGamepadLayoutAvailable(id) && inpututil.IsStandardGamepadButtonJustPressed(id, b) {
				return true
			}
		}
		return false
	}
	if riverCropPickerTap() || tap(e.KeyEscape, e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		g.closeCropPicker()
		return
	}
	if !e.IsFocused() {
		return
	}
	for i, k := range []e.Key{e.Key2, e.Key6, e.Key7, e.Key8} {
		if key(k) {
			g.cropTarget = seedDestinations[i]
			return
		}
	}
	if tap(e.KeyTab, e.StandardGamepadButtonFrontTopRight) {
		g.cropTarget = seedDestinations[(slices.Index(seedDestinations, g.cropTarget)+1)%len(seedDestinations)]
		return
	}
	if key(e.KeyPageUp) || key(e.KeyPageDown) {
		delta := 1
		if key(e.KeyPageUp) {
			delta = -1
		}
		g.seedPage(delta)
		return
	}
	if _, wheel := e.Wheel(); wheel != 0 {
		delta := 1
		if wheel > 0 {
			delta = -1
		}
		g.seedPage(delta)
		return
	}
	col, row := g.cropFocus%riverCropPickerCols, g.cropFocus/riverCropPickerCols
	if tap(e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft) {
		col--
	}
	if tap(e.KeyArrowRight, e.StandardGamepadButtonLeftRight) {
		col++
	}
	if tap(e.KeyArrowUp, e.StandardGamepadButtonLeftTop) {
		row--
	}
	if tap(e.KeyArrowDown, e.StandardGamepadButtonLeftBottom) {
		row++
	}
	row = max(0, min((len(crops)-1)/riverCropPickerCols, row))
	col = max(0, min(min(riverCropPickerCols-1, len(crops)-1-row*riverCropPickerCols), col))
	oldFocus := g.cropFocus
	g.cropFocus = row*riverCropPickerCols + col
	if oldFocus != g.cropFocus {
		return
	}
	choose := tap(e.KeyEnter, e.StandardGamepadButtonRightBottom) || key(e.KeySpace)
	if inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		mx, my := e.CursorPosition()
		g.cropPickerClick(mx, my)
		return
	}
	if choose {
		g.confirmRiverCrop(g.cropFocus)
	}
}

func (g *riverGame) drawCropPicker(dst *e.Image) {
	if !g.cropPicker {
		return
	}
	fill(dst, 0, 0, 1280, 720, rgb{15, 26, 26, 190})
	bevel(dst, 84, 62, 1112, 616, paper)
	g.ui.label(dst, 110, 83, "Túi hạt giống", 28, bark)
	bevel(dst, 1002, 82, 163, 40, oak)
	g.ui.fitLabel(dst, 1018, 92, 129, "Đóng • Esc", 17, cream)
	mx, my := e.CursorPosition()
	first, end := g.seedPageBounds()
	crops := r.Crops()
	for i := first; i < end; i++ {
		k := crops[i]
		b := riverCropBox(i)
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		owned := g.s.BagQty(r.SeedItem(k))
		bg := cream
		if owned == 0 {
			bg = invField
		}
		if i == g.cropFocus || b.contains(mx, my) {
			bg = maize
		}
		bevel(dst, x, y, w, h, bg)
		if k == g.s.SelectedCrop {
			border(dst, x+3, y+3, w-6, h-6, 2, bark)
		}
		if !g.drawSeedIcon(dst, k, x+25, y+30, 2) {
			g.ui.center(dst, x+25, y+17, "•", 20, bark)
		}
		g.ui.fitLabel(dst, x+50, y+10, w-58, k.Name(), 18, bark)
		detail := fmt.Sprintf("%d hạt", owned)
		if slot := g.s.SeedSlot(k); slot > 0 {
			detail += fmt.Sprintf("  ·  Ô %d", slot)
		}
		if owned == 0 {
			detail = fmt.Sprintf("Hết hạt · Quầy %d xu", g.s.SeedUnitPrice(k))
		}
		g.ui.fitLabel(dst, x+46, y+34, w-53, detail, 14, bark)
	}
	for i, b := range []box{seedPagePrev, seedPageNext} {
		label := "‹ Trước"
		enabled := first > 0
		if i == 1 {
			label = "Sau ›"
			enabled = end < len(crops)
		}
		bg := invField
		ink := invInk
		if enabled {
			bg = cream
			ink = bark
		}
		if enabled && b.contains(mx, my) {
			bg = honey
		}
		bevel(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), bg)
		g.ui.center(dst, float64(b.x+b.w/2), float64(b.y+9), label, 18, ink)
	}
	g.ui.center(dst, 640, 481, fmt.Sprintf("Trang %d/%d  ·  %d–%d/%d giống", first/riverCropPageSize+1, (len(crops)+riverCropPageSize-1)/riverCropPageSize, first+1, end, len(crops)), 19, bark)
	g.ui.center(dst, 640, 520, riverCropPickerPageHint, 15, invInk)
	focus := r.Crops()[g.cropFocus]
	target := g.cropTarget
	if target == 0 {
		target = g.s.SuggestedSeedSlot(focus)
	}
	action := fmt.Sprintf("Chọn giống: cầm ở ô %d.", target)
	if g.s.BagQty(r.SeedItem(focus)) == 0 {
		action = "Enter / A hoặc nhấp: mở quầy đúng giống, không tự mua."
	}
	if g.s.BagQty(r.SeedItem(focus)) > 0 && g.cropTarget >= 6 && focus == g.s.PrimarySeed() {
		if _, ok := g.seedHUDItem(g.cropTarget).Seed(); !ok {
			action = "Ô 2 giữ giống chính. Chọn ô chứa hạt để đổi chỗ."
		}
	}
	g.ui.fitLabel(dst, 112, 599, 366, "Ô đích: bấm số / nhấp ô / RB để đổi.", 17, bark)
	for i, slot := range seedDestinations {
		b := seedDestinationBox(i)
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		bg := invField
		if target == slot {
			bg = honey
		}
		bevel(dst, x, y, w, h, bg)
		id := g.seedHUDItem(slot)
		g.ui.fitLabel(dst, x+6, y+7, w-12, fmt.Sprintf("%d · %s", slot, riverInvName(id)), 14, bark)
	}
	g.ui.fitLabel(dst, 112, 556, 1045, g.riverRealtimeCropSchedule(focus)+"   •   "+action, 16, bark)
}
