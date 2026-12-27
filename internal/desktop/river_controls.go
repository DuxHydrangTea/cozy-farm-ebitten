package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"slices"
)

const (
	rhBuild = 10 + iota
	rhAct
	rhSave
	rhHelp
	rhUpgrade
	rhBuy
	rhCraft
	rhMove
	rhRemove
	rhCancel
	rhInventory
	rhCrop
	rhFarm
	rhGuide
	rhMap
	rhRod
	rhFishMode
	rhRow      = 30
	rhPenMode  = 50
	rhTreeMode = 51
)

type riverControl struct {
	id         int
	b          box
	label, key string
}

var riverTray = box{120, 602, 1040, 106}
var riverBack = riverControl{rhHelp, box{885, 570, 156, 42}, "Trở về", "F1"}

func (g *riverGame) catalogStart() int {
	return max(0, min(len(r.Buildable)-12, slices.Index(r.Buildable, g.kind)-6))
}
func (g *riverGame) controlsHUD() []riverControl {
	if g.help {
		return []riverControl{riverBack, riverGuideHelp}
	}
	if g.build {
		a := []riverControl{
			{rhBuy, box{135, 651, 150, 43}, "Mua", "P"},
			{rhCraft, box{291, 651, 157, 43}, "Chế tạo", "C"},
			{rhMove, box{454, 651, 160, 43}, "Di dời", "M"},
			{rhRemove, box{620, 651, 160, 43}, "Thu hồi", "R"},
			{rhCancel, box{786, 651, 175, 43}, "Hủy", "Esc"},
			{rhBuild, box{967, 651, 177, 43}, "Đóng kho", "B"},
		}
		if g.hiveBuildActive() {
			a[0].label = fmt.Sprintf("Mua %d xu", g.s.CoinScale(96))
			a[1].label = "Không chế tạo"
		}
		label := "Cây gỗ"
		if g.forestryBuild.active {
			label = "Kho xây dựng"
			a[0].label, a[1].label = "Tìm cô Liên", "Không chế tạo"
		}
		if g.moving < 0 {
			a = append(a, riverControl{rhTreeMode, box{297, 158, 205, 42}, label, g.riverHint("J", "LB/RB")})
		}
		if !g.forestryBuild.active && g.kind.Pen() && g.moving < 0 {
			label := "Chuồng có sân"
			if g.penBuild.custom {
				label = "Sân tự do"
			}
			a = append(a, riverControl{rhPenMode, box{297, 112, 205, 42}, label, "E"})
		}
		for i := range r.QuickSlotCount {
			a = append(a, riverControl{6 + i, box{135 + i*65, 544, 60, 54}, "", fmt.Sprint(6 + i)})
		}
		return a
	}
	save := "Lưu"
	if g.path == "" {
		save = "Không lưu"
	}
	a := []riverControl{
		{rhInventory, box{1050, 110, 155, 40}, "Túi", "I"},
		{rhBuild, box{680, 613, 150, 40}, "Xây dựng", "B"},
		{rhAct, box{836, 613, 155, 40}, "Tương tác", "E"},
		{rhSave, box{997, 613, 150, 40}, save, "F5"},
		{rhUpgrade, box{680, 658, 311, 40}, fmt.Sprintf("Nâng bình  ·  %d xu", g.s.CoinScale(25)), "U"},
		{rhHelp, box{997, 658, 150, 40}, "Trợ giúp", "F1"},
	}
	a = append(a, riverControl{rhFarm, box{1050, 157, 155, 40}, "Nông vụ", "F2"}, riverControl{rhMap, box{1050, 204, 155, 40}, "Bản đồ", "F4"})
	a = append(a, riverControl{rhRod, fishFarmRodHUD, g.fishingLabel(), "F"})
	if g.fishing.selected {
		a = append(a, riverControl{rhFishMode, fishFarmModeHUD, fishingModeName(g.fishing.mode), "J"})
	}
	cropLabel := "Hạt giống"
	if g.tool == r.Sow {
		cropLabel = fmt.Sprintf("%s · %d hạt", g.s.SelectedCrop.Name(), g.s.BagQty(r.SeedItem(g.s.SelectedCrop)))
	}
	a = append(a, riverControl{rhCrop, box{22, 100, 260, 38}, cropLabel, "G"})
	if g.riverGuideVisible() {
		a = append(a, riverGuideHide)
	}
	if g.s.Level >= 4 {
		a[4].label = "Bình đã tối đa"
	}
	for i, name := range r.Tools {
		if i == int(r.Sow) {
			name = g.s.PrimarySeed().Name()
		}
		a = append(a, riverControl{i + 1, box{134 + i*67, 614, 62, 83}, name, fmt.Sprint(i + 1)})
	}
	for i := range r.QuickSlotCount {
		a = append(a, riverControl{6 + i, box{469 + i*67, 614, 62, 83}, "", fmt.Sprint(6 + i)})
	}
	return a
}
func (g *riverGame) hitHUD(x, y int) int {
	for _, c := range g.controlsHUD() {
		if c.b.contains(x, y) {
			return c.id
		}
	}
	if g.help {
		return -1
	}
	if g.build && (box{22, 112, 267, 419}).contains(x, y) {
		if g.forestryBuild.active {
			if y >= 160 && y < 325 {
				return rhRow + (y-160)/55
			}
			return -1
		}
		if y >= 158 && y < 470 {
			return rhRow + (y-158)/26
		}
		return -1
	}
	if g.riverGuideVisible() && riverGuideBox.contains(x, y) {
		return -1
	}
	if g.fishingHUDHit(x, y) || riverTray.contains(x, y) || (box{22, 20, 306, 70}).contains(x, y) || (box{972, 20, 285, 70}).contains(x, y) || riverWorldNoticeBounds(riverWorldNoticeY).contains(x, y) || g.hitRiverVisibleTopNotices(x, y) {
		return -1
	}
	return 0
}
func (g *riverGame) hoverHUD() int { return g.hoveredHUD }

// The surface that receives the press owns the entire drag. Crossing the
// toolbar cancels a world charge rather than firing at the player's feet.
// routeRiverAim keeps world/tool targeting unchanged. The crop card also
// remembers which input was aiming, because a HUD hover clears pointer even
// when the mouse is active, and a parked mouse is not new aiming input.
func (g *riverGame) routeRiverAim(in riverInput, x, y int, over, press, down, space bool) {
	mouse := x != g.mouseX || y != g.mouseY || press
	if mouse {
		g.inspectMouse = true
	}
	if over {
		g.pointer = false
	} else if mouse {
		g.pointer = true
	}
	g.mouseX, g.mouseY = x, y
	if ((in.dx != 0 || in.dy != 0) && !down && g.held == 0) || space || (in.use && !press) {
		g.pointer = false
		g.inspectMouse = false
	}
}

// A purchase button targets the selected catalog row, not the screen rectangle.
type riverMouseAcquirePress struct {
	source *r.State
	kind   r.Kind
}

func (g *riverGame) disarmRiverMouseAcquire() {
	g.mouseAcquire = riverMouseAcquirePress{}
	if g.pressedHUD == rhBuy || g.pressedHUD == rhCraft {
		g.pressedHUD = 0
	}
}

func (g *riverGame) routeMouse(in *riverInput, x, y int, press, down, release bool) (bool, int) {
	hit := g.hitHUD(x, y)
	if press {
		g.pressedHUD = hit
		g.slotMouse = riverSlotPress{}
		if hit == 2 || hit >= 6 && hit <= 8 {
			g.slotMouse = riverSlotPress{g.s, g.seedHUDItem(hit)}
		}
		g.mouseAcquire, g.mouseSleep = riverMouseAcquirePress{}, riverMouseSleepPress{}
		if hit == rhAct {
			// Hovering a HUD button removes free mouse aim. Bind the same
			// facing tile the action would target at the start of this frame.
			p := r.Locate(g.s.Player)
			g.mouseSleep = g.riverMouseSleepAt(p.Add(g.dir.Row, g.dir.Col))
		}
		if hit == rhBuy || hit == rhCraft {
			g.mouseAcquire = riverMouseAcquirePress{source: g.s, kind: g.kind}
		}
		g.mouseWorld = hit == 0
		if g.mouseWorld {
			switch g.armedHUD {
			case rhMove:
				in.move = true
			case rhRemove:
				in.remove = true
			default:
				in.use = true
			}
			g.armedHUD = 0
		}
	}
	over := hit != 0 || g.pressedHUD != 0
	// A newer selection or catalog-mode edge supersedes a pending numbered
	// HUD click, even if the button stays held or both edges share a frame.
	// Keep the drag UI-owned: its later release must never use a world tool.
	if g.pressedHUD >= 1 && g.pressedHUD <= 5+r.QuickSlotCount &&
		(in.number != 0 || in.cycle != 0 || in.padDpad != 0 || in.build || in.cancel) {
		g.pressedHUD, g.slotMouse = 0, riverSlotPress{}
		g.mouseWorld = false
	}
	if g.mouseWorld && hit != 0 {
		g.held = 0
		g.mouseWorld = false
	}
	in.down = in.down || g.mouseWorld && down
	if !release {
		return over, 0
	}
	prev, acquisition, sleep := g.pressedHUD, g.mouseAcquire, g.mouseSleep
	g.pressedHUD, g.mouseAcquire, g.mouseSleep = 0, riverMouseAcquirePress{}, riverMouseSleepPress{}
	g.mouseWorld = false
	if hit <= 0 || prev != hit {
		return over, 0
	}
	// A seed/quick slot is bound to the exact item and state at press time.
	if (hit == 2 || hit >= 6 && hit <= 8) && (g.slotMouse.source != g.s || g.slotMouse.id != g.seedHUDItem(hit)) {
		return over, 0
	}
	// A wheel or keyboard/controller catalog change can arrive on release,
	// before stepRiver applies the new row.
	if (hit == rhBuy || hit == rhCraft) && (acquisition.source != g.s ||
		acquisition.kind != g.kind || in.cycle != 0 || in.number > 0 || in.build || in.cancel) {
		return over, 0
	}
	if hit == rhCancel && g.armedHUD != 0 {
		g.armedHUD = 0
		return true, hit
	}
	if g.swing != nil && hit != rhHelp && hit != rhSave && hit != rhGuide {
		return true, 0
	}
	if !g.help && g.moving >= 0 && g.build && hit != rhCancel && hit != rhBuild {
		g.say("Đặt vật thể hoặc hủy di dời trước")
		return true, 0
	}
	g.armedHUD = 0
	switch hit {
	case rhBuild:
		if g.moving >= 0 {
			g.moving = -1
		}
		in.build = true
	case rhTreeMode:
		in.treeMode = true
		in.use = false
	case rhPenMode:
		in.act = true
		in.use = false
	case rhAct:
		in.mouseAct, in.mouseSleep = !in.act, sleep
		in.act = true
	case rhUpgrade:
		in.upgrade = true
	case rhBuy:
		in.buy = true
	case rhCraft:
		in.craft = true
	case rhCancel:
		in.cancel = true
	case rhMove, rhRemove:
		g.armedHUD = hit
	case rhHelp, rhSave, rhInventory, rhCrop, rhFarm, rhGuide, rhMap, rhRod, rhFishMode:
		return true, hit
	default:
		if hit >= rhRow {
			if g.forestryBuild.active {
				g.selectForestryRow(hit - rhRow)
			} else {
				g.cancelHiveBuild()
				g.kind = r.Buildable[g.catalogStart()+hit-rhRow]
			}
			g.quickActive = 0
		} else {
			in.number = hit
		}
	}
	return true, hit
}

func (g *riverGame) riverStatus(dst *e.Image) {
	s, u := g.s, g.ui
	bevel(dst, 22, 20, 306, 70, paper)
	u.fitLabel(dst, 39, 25, 271, g.riverRealtimeClockText(), 22, bark)
	u.fitLabel(dst, 39, 55, 271, fmt.Sprintf("%s   /   %d xu   /   %d vật liệu", riverHUDWeather(s), s.Coins, s.Wood), 16, bark)
	bevel(dst, 972, 20, 285, 70, paper)
	u.label(dst, 990, 28, fmt.Sprintf("Bình  %d / %d     •     Cấp %d", s.Can, s.Capacity(), s.Level+1), 19, bark)
	fill(dst, 990, 60, 249, 14, bark)
	fill(dst, 992, 62, 245, 10, deep)
	w := 245 * float64(s.Can) / float64(s.Capacity())
	fill(dst, 992, 62, w, 10, rgb{49, 154, 203, 255})
	fill(dst, 992, 62, w, 3, rgb{151, 236, 244, 255})
}
func (g *riverGame) riverButton(dst *e.Image, c riverControl) {
	c = g.riverPresentControl(c)
	b := c.b
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	if (c.id == 2 && !g.build) || c.id >= 6 && c.id <= 8 {
		id := g.seedHUDItem(c.id)
		if seed, ok := id.Seed(); ok {
			selected := g.activeRiverHotbarSlot() == c.id && g.s.SelectedCrop == seed
			g.drawSeedSlot(dst, b, seed, c.key, selected, g.hoverHUD() == c.id)
			return
		}
	}
	if c.id >= 6 && c.id <= 8 {
		id := g.quickLinks()[c.id-6]
		g.invSlot(dst, b, id, id.Quantity(g.s), c.key, g.activeRiverHotbarSlot() == c.id, g.pressedHUD == c.id, g.hoverHUD() == c.id)
		return
	}
	color := paper
	if g.hoverHUD() == c.id {
		color = white
		if g.pressedHUD == c.id {
			y += 2
		}
	}
	tool := c.id >= 1 && c.id <= 5
	if tool && g.activeRiverHotbarSlot() == c.id || g.armedHUD == c.id || c.id == rhRod && g.fishing.selected {
		color = honey
		y -= 4
		fill(dst, x+3, y-2, w-6, h+4, maize)
	}
	bevel(dst, x, y, w, h, color)
	u := g.ui
	if tool {
		if !g.drawToolIcon(dst, r.Tool(c.id-1), x+w/2, y+37) {
			riverGlyph(dst, c.id, x+14, y+17)
		}
		size := 14.
		if width := u.measure(c.label, size); width > w-6 {
			size *= (w - 6) / width
		}
		u.center(dst, x+w/2, y+56, c.label, size, bark)
		if c.key != "" {
			fill(dst, x+5, y+5, 20, 21, bark)
			u.center(dst, x+15, y+5, c.key, 14, paper)
		}
		if c.id == 2 || c.id == 3 {
			n := g.s.Can
			if c.id == 2 {
				n = g.s.BagQty(r.SeedItem(g.s.SelectedCrop))
			}
			label := fmt.Sprint(n)
			ww := max(19., u.measure(label, 13)+6)
			fill(dst, x+w-ww-3, y+4, ww, 20, farmGreen)
			u.center(dst, x+w-ww/2-3, y+5, label, 13, white)
		}
	} else {
		kw := max(24., u.measure(c.key, 13)+12)
		fill(dst, x+w-kw-9, y+8, kw, 22, bark)
		u.center(dst, x+w-kw/2-9, y+9, c.key, 13, paper)
		u.fitLabel(dst, x+13, y+7, w-kw-29, c.label, 17, bark)
	}
}
func (g *riverGame) riverDock(dst *e.Image) {
	bevel(dst, float64(riverTray.x), float64(riverTray.y), float64(riverTray.w), float64(riverTray.h), oak)
	for _, c := range g.controlsHUD() {
		if !g.help && c.id != rhGuide {
			g.riverButton(dst, c)
		}
	}
	if g.build {
		text := g.problem
		if text == "" {
			text = g.riverPlacementPrompt()
			if summary := g.penBuildSummary(); summary != "" {
				text = summary
			}
		}
		if g.armedHUD == rhMove {
			text = "Chọn vật thể cần di dời"
		}
		if g.armedHUD == rhRemove {
			text = "Chọn vật thể cần thu hồi"
		}
		name := r.Catalog[g.preview.Kind].Name
		if g.riverBuildingReturnPending() {
			name = r.Catalog[g.buildingReturn.quote.Kind()].Name
			text = "Chờ thu hồi · Chọn lại ô viền vàng"
		}
		if summary := g.warehouseBuildPreviewSummary(); summary != "" {
			text = summary
		}
		if g.forestryBuild.active {
			name = g.forestSpecies().Name
			text = g.forestryDockText()
		}
		if g.hiveBuildActive() {
			name = "Tổ ong"
			text = g.hiveDockText()
		}
		fill(dst, 135, 613, 1009, 32, deep)
		g.ui.fitLabel(dst, 150, 617, 978, name+"   •   "+text, 17, paper)
	}
	// Retain the old tool/quick-link explanations on hover, but move their
	// strip just above a visible fishing HUD rather than painting underneath.
	tooltipY := 554.
	if b, visible := g.fishingHUDBounds(); visible {
		tooltipY = float64(b.y - 46)
	}
	if id := g.hoverHUD(); id >= 6 && id <= 8 {
		item := g.quickLinks()[id-6]
		hint := g.riverHint("Mở túi (I) để gắn vật phẩm", "Menu mở túi để gắn vật phẩm")
		if item != r.QuickEmpty {
			hint = riverInvName(item)
			if item.Quantity(g.s) == 0 {
				hint += " • Hết vật phẩm"
			}
		}
		fill(dst, 338, tooltipY, 329, 36, deep)
		g.ui.center(dst, 502, tooltipY+4, hint, 16, paper)
	} else if id := g.hoverHUD(); id >= 1 && id <= 5 {
		hint := [5]string{"Cuốc đất cỏ trống để gieo hạt", "Gieo hạt trên đất đã cuốc", g.riverHint("Giữ chuột để tưới nhiều ô", "Giữ A để tưới nhiều ô"), "Thu hoạch cây chín và cất vào túi", "Rìu: cây lớn 3 nhát, cây non 1. Đến gần để nhặt gỗ."}[id-1]
		if id == 1 && g.s.ToolUpgrades.Hoe == 1 {
			hint = "Cuốc cấp 1 · Dải 1×2, chỉ cuốc các ô hợp lệ"
		}
		if id == 5 && g.s.ToolUpgrades.Axe == 1 {
			hint = "Rìu cấp 1 · Cây lớn 2 nhát, cây non 1"
		}
		if id == 2 {
			c := g.s.PrimarySeed()
			hint = fmt.Sprintf("Hạt %s × %d  ·  Gieo trên đất đã cuốc", c.Name(), g.s.BagQty(r.SeedItem(c)))
		}
		fill(dst, 136, tooltipY+6, 534, 36, deep)
		g.ui.center(dst, 403, tooltipY+11, hint, 17, paper)
	}
}

// Keep the selected seed visible while previewing the crop under the cursor.
func (g *riverGame) toolIcon(tool r.Tool) (string, r.Crop) {
	switch tool {
	case r.Hoe:
		return "hoe", 0
	case r.Pour:
		return "wateringCan", 0
	case r.Clear:
		if _, ok := g.s.SurfaceResourceAt(g.aim); ok {
			return "pickaxe", 0
		}
		if g.aim.Valid() {
			if i := g.s.Index(g.aim); i >= 0 && g.s.Objects[i].Kind == r.Rock {
				return "pickaxe", 0
			}
		}
		return "axe", 0
	case r.Reap:
		if g.aim.Valid() {
			if f, ok := g.s.Fields[g.aim.ID()]; ok && f.Planted {
				return "", f.Crop
			}
		}
	}
	return "", g.s.SelectedCrop
}

// Zero-based produce cells in the 8-column Food sheet. Each field crop
// has its seed immediately to its right. The two berry bushes have no packet.
var hotbarProduce = map[r.Crop]int{
	r.CropWheat: 24, r.CropTomato: 32, r.CropCarrot: 34, r.CropEggplant: 60,
	r.CropCorn: 56, r.CropPumpkin: 48, r.CropWhiteCarrot: 58, r.CropCabbage: 42,
	r.CropCucumber: 50, r.CropChili: 52, r.CropRedPepper: 28, r.CropYellowPepper: 36,
	r.CropGreenPepper: 44, r.CropWatermelon: 26, r.CropSunflower: 64, r.CropGarlic: 72,
	r.CropPotato: 80, r.CropStrawberry: 88, r.CropBeetroot: 66, r.CropBrownOnion: 74,
	r.CropLeek: 82, r.CropGrape: 40, r.CropRedBerry: 68, r.CropPurpleBerry: 69,
}

func (g *riverGame) drawToolIcon(dst *e.Image, tool r.Tool, x, y float64) bool {
	key, crop := g.toolIcon(tool)
	im := g.art[key]
	if key == "" {
		sheet := g.art["hotbarFood"]
		cell, ok := hotbarProduce[crop]
		if sheet == nil || !ok || (tool == r.Sow && (crop == r.CropRedBerry || crop == r.CropPurpleBerry)) {
			return g.crop.DrawIcon(dst, crop, tool == r.Sow, x, y, 2)
		}
		if tool == r.Sow {
			cell++
		}
		im = cutRiver(sheet, cell%8*16, cell/8*16, 16, 16)
	}
	if im == nil {
		return false
	}
	op := e.DrawImageOptions{Filter: e.FilterNearest}
	op.GeoM.Scale(2, 2)
	op.GeoM.Translate(x-16, y-16)
	dst.DrawImage(im, &op)
	return true
}

func (g *riverGame) drawSeedIcon(dst *e.Image, c r.Crop, x, y, scale float64) bool {
	if k, ok := hotbarProduce[c]; ok && g.art["hotbarFood"] != nil && c != r.CropPurpleBerry && c != r.CropRedBerry {
		k++
		im := cutRiver(g.art["hotbarFood"], k%8*16, k/8*16, 16, 16)
		op := e.DrawImageOptions{Filter: e.FilterNearest}
		op.GeoM.Scale(scale, scale)
		op.GeoM.Translate(x-8*scale, y-8*scale)
		dst.DrawImage(im, &op)
		return true
	}
	return g.crop.DrawIcon(dst, c, true, x, y, scale)
}
func (g *riverGame) drawSeedSlot(dst *e.Image, b box, c r.Crop, key string, active, hover bool) {
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	qty := g.s.BagQty(r.SeedItem(c))
	bg := paper
	if qty == 0 {
		bg = invField
	}
	if hover {
		bg = white
	}
	if active {
		bg = honey
		y -= 3
		fill(dst, x+3, y-2, w-6, h+4, maize)
	}
	bevel(dst, x, y, w, h, bg)
	sc := 2.
	if h < 60 {
		sc = 1
	}
	g.drawSeedIcon(dst, c, x+w/2, y+h/2, sc)
	fill(dst, x+4, y+4, 18, 18, bark)
	g.ui.center(dst, x+13, y+3, key, 13, paper)
	text := fmt.Sprint(qty)
	ww := max(18., g.ui.measure(text, 13)+6)
	ink := invGreen
	if qty == 0 {
		ink = bark
	}
	fill(dst, x+w-ww-3, y+4, ww, 18, ink)
	g.ui.center(dst, x+w-ww/2-3, y+3, text, 13, white)
	g.ui.fitLabel(dst, x+4, y+h-21, w-8, c.Name(), 13, bark)
}

// Original 12-pixel tool silhouettes, drawn at integer scale.
func riverGlyph(dst *e.Image, id int, x, y float64) {
	icons := [5][12]string{
		{"      ####  ", "     #sssw# ", "    #sssww# ", "    #sw##w# ", "     #w# #s#", "    #w#  #s#", "   #w#    # ", "  #w#       ", " #w#        ", "#w#         ", " #          ", "            "},
		{"     ##  ## ", "    #gg##g# ", "     ##g##  ", "  ####g###  ", " #wwwwwwww# ", "  #pppppp#  ", "  #ppggpp#  ", "  #pgggpp#  ", "  #ppgppp#  ", "  #wwwwww#  ", "  ########  ", "            "},
		{"    ####    ", "   #bbbb#   ", "   #b##b#   ", "## #######  ", "#b##bbbbb## ", " #bbbaaaab# ", "  #bbbbb#b# ", "   #bbbb##  ", "   #bbbb#   ", "   ######   ", "            ", "            "},
		{"     #####  ", "    #sssss# ", "   #ss###ss#", "   #s#   #s#", "    #    #s#", "        #ss#", "      ##ss# ", "     #w###  ", "    #w#     ", "   #w#      ", "  #w#       ", "   #        "},
		{"     ##     ", "    #ss###  ", "    #sssw#  ", "   #sssw#   ", "   #ss#w#   ", "    ##w#    ", "    #w#     ", "   #w#      ", "  #w#       ", " #w#        ", "#w#         ", " #          "},
	}
	for row, line := range icons[id-1] {
		for col, ch := range line {
			c := bark
			switch ch {
			case ' ':
				continue
			case 's':
				c = rgb{184, 210, 222, 255}
			case 'w':
				c = oak
			case 'g':
				c = moss
			case 'p':
				c = white
			case 'b':
				c = rgb{41, 141, 190, 255}
			case 'a':
				c = rgb{141, 228, 244, 255}
			}
			fill(dst, x+3*float64(col), y+3*float64(row), 3, 3, c)
		}
	}
}
