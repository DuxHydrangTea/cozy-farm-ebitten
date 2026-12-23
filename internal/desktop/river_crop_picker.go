package desktop

import (
	"fmt"
	"slices"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const riverCropPickerCols = 5

var riverCropClose = box{1002, 82, 163, 40}

func riverCropBox(i int) box {
	return box{107 + i%riverCropPickerCols*214, 146 + i/riverCropPickerCols*68, 210, 61}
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
	g.closeCropPicker()
	if g.s.BagQty(r.SeedItem(crop)) == 0 {
		// Browse the existing shop without changing the selected field tool,
		// the chosen seed, or the player's stock and wallet.
		g.openFarmPanel(farmShop, -1)
		p := &g.farmPanel
		p.pick, p.page, p.focus = crop, index/8, fCell+index%8
		p.message = "Hết hạt " + crop.Name() + " · Xem đường đến tiệm giống trong phố."
		return
	}
	g.s.SelectedCrop, g.tool = crop, r.Sow
	g.say("Hạt đang chọn: " + crop.Name())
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
	g.cropFocus = row*riverCropPickerCols + col
	choose := tap(e.KeyEnter, e.StandardGamepadButtonRightBottom) || key(e.KeySpace)
	if inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		mx, my := e.CursorPosition()
		if riverCropClose.contains(mx, my) {
			g.closeCropPicker()
			return
		}
		for i := range crops {
			if riverCropBox(i).contains(mx, my) {
				g.cropFocus = i
				choose = true
				break
			}
		}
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
	bevel(dst, 84, 62, 1112, 565, paper)
	g.ui.label(dst, 110, 83, "Chọn giống để gieo", 28, bark)
	bevel(dst, 1002, 82, 163, 40, oak)
	g.ui.fitLabel(dst, 1018, 92, 129, "Đóng • Esc", 17, cream)
	mx, my := e.CursorPosition()
	for i, k := range r.Crops() {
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
		if !g.crop.DrawIcon(dst, k, true, x+25, y+30, 1.8) {
			g.ui.center(dst, x+25, y+17, "•", 20, bark)
		}
		g.ui.fitLabel(dst, x+50, y+10, w-58, k.Name(), 18, bark)
		detail := fmt.Sprintf("%d hạt · Bán %d xu", owned, k.HarvestCoins())
		if owned == 0 {
			detail = fmt.Sprintf("Hết hạt · Quầy %d xu", r.SeedPrice(k))
		}
		g.ui.fitLabel(dst, x+46, y+34, w-53, detail, 14, bark)
	}
	focus := r.Crops()[g.cropFocus]
	action := "Enter / A hoặc nhấp: chọn hạt để gieo."
	if g.s.BagQty(r.SeedItem(focus)) == 0 {
		action = "Enter / A hoặc nhấp: mở quầy đúng giống, không tự mua."
	}
	g.ui.fitLabel(dst, 112, 568, 1045, farmCropTiming(focus)+"   •   "+action, 16, bark)
}
