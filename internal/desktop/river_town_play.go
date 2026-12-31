package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Zone UI is ephemeral. Wallet, bag, farm and clock remain in the same State.
type riverTownUI struct {
	bag           bool
	page, pressed int
	fishingFocus  int
	want          *r.Crop
	wantFeed      bool
}

func (g *riverGame) openTownCollectionPanel() bool {
	if !g.townUI.bag || g.s == nil || !g.s.InTown() {
		return false
	}
	g.townUI.bag = false
	g.townUI.pressed = 0
	return g.openCollectionPanel()
}
func (g *riverGame) townModalOpen() bool {
	return (g.renderTown() != nil && g.renderTown().open) || g.gardenModal() || g.affinityModal() || g.collectionModal() || g.kitchenPanel.owner != nil || g.marketPanel.mode != 0 || g.forge.owner != nil || g.fishingModal() || g.residentOrders.open || g.townTrade.open || g.townUI.bag || g.mapOpen || g.help || g.saveExit.open
}
func (g *riverGame) townActionCaption() string {
	scene := g.renderState()
	if scene.NearTravel() {
		return "Về nông trại"
	}
	if scene.NearbyVenue() == r.GardenBoardID {
		return "Bảng vườn cộng đồng"
	}
	if scene.AtKitchen() {
		return "Bếp quán trọ · nấu ăn"
	}
	switch scene.NearbyMarket() {
	case r.MarketStallMode:
		if scene.PlayerMarketView().IsOpen {
			return "Quầy của bạn · đang mở"
		}
		return "Quầy của bạn · đã đóng"
	case r.MarketFairMode:
		if r.FairPhaseAt(r.FairCalendarDay(scene.Minutes), scene.Minutes) == r.FairOpen {
			return "Hội chợ đang diễn ra"
		}
		return fmt.Sprintf("Hội chợ · ngày %d", r.FairNextDay(scene.Minutes))
	}
	switch scene.NearbyTownService() {
	case "seed_shop":
		return "Mua hạt / cám"
	case "produce_market":
		return "Bán nông sản"
	case "blacksmith":
		return "Nâng cấp công cụ"
	}
	if id := scene.NearbyResidentGreetingAt(g.townPoseTime()); id != "" {
		if !scene.ResidentMet(id) {
			return "Làm quen " + r.ResidentOrderName(id)
		}
		return "Trò chuyện " + r.ResidentOrderName(id)
	}
	if scene.NearbyResident() != "" || scene.NearbyVenue() != "" {
		return "Trò chuyện"
	}
	return "Tương tác"
}
func (g *riverGame) travelTown() bool {
	g.closeGardenBoard()
	g.gardenCeremonyFlash = 0
	g.closeAffinity(false)
	g.closeCollectionPanel(false)
	g.fishingDisarm(true)
	g.fishing.selected = false
	if !g.s.TryTravel() {
		return false
	}
	if g.mmoTown != nil && !g.s.InTown() {
		g.mmoTown.leave()
	}
	g.velocity = world.Vec{}
	g.follow.reset(g.s.Player)
	if g.quickActive != 0 {
		g.emptyRiverHand()
	}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.mouseWorld, g.pointer, g.inspectMouse = false, false, false
	g.build, g.mapOpen, g.guideOpen, g.help, g.walk = false, false, false, false, false
	g.effects = nil
	g.swing = nil
	g.moving = -1
	g.mouseSleep = riverMouseSleepPress{}
	g.mouseAcquire = riverMouseAcquirePress{}
	g.plantClear = riverPlantClear{}
	g.buildingReturn = riverBuildingReturn{}
	g.pathReclaim = riverPathReclaim{}
	g.dir = r.At(1, 0)
	if g.s.InTown() {
		g.dir = r.At(-1, 0)
		g.say("Vào " + rc.Active().Town.Name + " · F4 xem sơ đồ các quầy")
	} else {
		g.say("Đã về nông trại")
	}
	g.aim = r.Locate(g.s.Player).Add(g.dir.Row, g.dir.Col)
	return true
}
func (g *riverGame) showTownMerchantRoute(c *r.Crop) {
	g.townUI.want = c
	g.townUI.wantFeed = c == nil
	g.farmActivate(fClose)
	g.showRiverMap()
	q := r.FarmTownGate()
	g.mapPin.pin = q
	g.mapPin.hasPin = true
	g.mapPin.cursor = q
	g.mapPin.cursorVisible = true
	g.mapPin.note = "Cổng sang phố · Theo ghim rồi bấm E / X tại biển."
}
func (g *riverGame) townAct() {
	if g.s.NearTravel() {
		if !g.travelTown() {
			g.say("Lối đi đang bị chắn.")
		}
		return
	}
	if g.s.NearbyVenue() == r.GardenBoardID {
		g.openGardenBoard()
		return
	}
	if g.s.AtKitchen() {
		g.openKitchen()
		return
	}
	if mode := g.s.NearbyMarket(); mode != 0 {
		g.openPlayerMarket(mode)
		return
	}
	switch g.s.NearbyTownService() {
	case "seed_shop":
		if g.townUI.want != nil {
			g.openTownTradeForSeed(*g.townUI.want)
			g.townUI.want = nil
		} else {
			if g.openTownTrade(r.TownBuy) && g.townUI.wantFeed {
				g.townTradeChoose(r.RationItem)
			}
		}
		g.townUI.wantFeed = false
		return
	case "produce_market":
		g.openTownTrade(r.TownSell)
		return
	case "blacksmith":
		g.openForge()
		return
	}
	town := rc.Active().Town
	before := g.s.ResidentAffinityAt(g.s.NearbyResidentGreetingAt(g.townPoseTime()), g.townPoseTime()).Score
	if id, first := g.s.GreetResidentAt(g.townPoseTime()); id != "" {
		for _, n := range town.Residents {
			if n.ID == id {
				line := g.s.AffinityGreeting(id)
				if line == "" {
					line = n.Line
				}
				line = g.gardenResidentLine(id, line)
				msg := n.Name + ": " + line
				if first {
					msg = "Đã làm quen " + n.Name + " · " + n.Line
				}
				after := g.s.ResidentAffinityAt(id, g.townPoseTime()).Score
				if after > before {
					msg += fmt.Sprintf(" · +%d thiện cảm", after-before)
				}
				if after/25 > before/25 {
					msg += " · Mẩu chuyện mới!"
				}
				g.say(msg)
				g.affinityNoticeID = id
				return
			}
		}
	}
	resident, venue := g.s.NearbyResident(), g.s.NearbyVenue()
	for _, n := range town.Residents {
		if n.ID == resident || resident == "" && venue != "" && n.Venue == venue {
			g.say(n.Name + ": " + n.Line)
			return
		}
	}
	for _, f := range town.Fixtures {
		if venue != "" && f.ID == venue {
			g.say(f.Name + " · F4 xem sơ đồ khu phố")
			return
		}
	}
	if len(rc.Active().TownLife.Routines) != 0 {
		g.say("Đến gần cư dân để làm quen, quầy hoặc biển lối về.")
	} else {
		g.say("Đến gần người dân, quầy hàng hoặc lối về.")
	}
}
func (g *riverGame) stepTown(in riverInput, run bool) {
	if g.townModalOpen() {
		return
	}
	before := g.s.Player
	if in.dx != 0 || in.dy != 0 {
		g.dir = riverDirection(in.dx, in.dy)
	}
	if in.act && in.dx == 0 && in.dy == 0 {
		g.velocity = world.Vec{}
	}
	g.detourSeen = true
	var sidestep bool
	g.velocity, sidestep = g.s.MoveWithDetour(g.velocity, world.Vec{X: in.dx, Y: in.dy}, run, false,
		!g.fishing.selected && !in.use && !in.down && !in.act && !in.move && !in.remove, &g.detour)
	if sidestep {
		g.dir = riverDirection(g.s.Player.X-before.X, g.s.Player.Y-before.Y)
	}
	g.follow.advance(g.s.Player)
	g.animateStep(before)
	g.aim = r.Locate(g.s.Player).Add(g.dir.Row, g.dir.Col)
	if g.fishing.selected && in.fishRaw.Mouse && in.fishRaw.MouseWorld && in.dx == 0 && in.dy == 0 {
		v := g.cameraPixels().worldAt(g.mouseX, g.mouseY)
		g.dir = riverDirection(v.X-g.s.Player.X, v.Y-g.s.Player.Y)
		g.aim = r.Locate(g.s.Player).Add(g.dir.Row, g.dir.Col)
	}
	if g.fishingStep(in, int64(g.frame)) {
		return
	}
	if in.act {
		g.townAct()
	}
}
func townPadTap(button e.StandardGamepadButton) bool {
	for _, id := range e.AppendGamepadIDs(nil) {
		if e.IsStandardGamepadLayoutAvailable(id) && inpututil.IsStandardGamepadButtonJustPressed(id, button) {
			return true
		}
	}
	return false
}
func (g *riverGame) townClick(buttons []box) int {
	x, y := e.CursorPosition()
	g.mouseX, g.mouseY = x, y
	hit := 0
	for i, b := range buttons {
		if b.contains(x, y) {
			hit = i + 1
			break
		}
	}
	if inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		g.townUI.pressed = hit
	}
	if inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft) {
		old := g.townUI.pressed
		g.townUI.pressed = 0
		if old == hit {
			return hit
		}
	}
	return 0
}

var townBookClose = riverControl{rhHelp, box{892, 120, 120, 42}, "Đóng", "Esc"}
var townCollectionButton = box{282, 200, 164, 39}
var townAffinityButton = box{456, 200, 165, 39}
var townBookSave = box{435, 565, 138, 42}
var townBookExit = box{705, 565, 138, 42}
var townPagePrev = box{282, 564, 132, 44}
var townPageNext = box{867, 564, 132, 44}

func (g *riverGame) townBagItems() []r.FarmItem {
	var out []r.FarmItem
	for id := r.FarmItem(0); id < r.FarmItemCount; id++ {
		if g.s.BagQty(id) > 0 {
			out = append(out, id)
		}
	}
	return out
}
func (g *riverGame) updateTown(f *riverSaveFrame) error {
	if g.tickMMOTown() {
		g.velocity = world.Vec{}
		return nil
	}
	if g.cropReview != nil {
		return g.updateCropReview()
	}
	if g.forge.owner != nil {
		g.velocity = world.Vec{}
		// F5 already saved this frame's pre-purchase snapshot. Consume its
		// input frame rather than charging after a coalesced, stale save.
		if f.handled {
			g.interruptForgeInput()
			return nil
		}
		if g.tickForge() {
			return f.save(g, true, false, false, g.writeRiverObserved)
		}
		return nil
	}
	if g.townTrade.open {
		g.velocity = world.Vec{}
		// F5 has already captured the pre-purchase state; never execute a
		// tree-shop confirmation in that same handled save frame.
		if f.handled && g.townTrade.trees {
			g.interruptTreeShopInput()
			return nil
		}
		g.tickTownTrade()
		return nil
	}
	key := inpututil.IsKeyJustPressed
	in := riverControls()
	if !e.IsFocused() {
		g.velocity = world.Vec{}
		g.townUI.pressed = 0
		return nil
	}
	bagTap := key(e.KeyI) || townPadTap(e.StandardGamepadButtonCenterRight)
	mapTap := riverMapToggleTap()
	close := in.cancel
	switch {
	case g.help:
		if f.handled {
			g.townUI.pressed = 0
			return nil
		}
		if close || key(e.KeyF1) || townPadTap(e.StandardGamepadButtonRightStick) || g.townClick([]box{townBookClose.b}) == 1 {
			g.riverHelpFrame(true, false)
			g.townUI.pressed = 0
		}
		g.runRiverMotionHelp(riverMotionTownHelp, !g.help)
		return nil
	case g.mapOpen:
		if close || mapTap || g.townClick([]box{riverMapClose.b}) == 1 {
			g.mapOpen = false
			g.townUI.pressed = 0
		}
		return nil
	case g.townUI.bag:
		click := g.townClick([]box{townBookClose.b, townPagePrev, townPageNext, townBookSave, townBookExit, fishTownBagRod, fishTownBagMode, townCollectionButton, townAffinityButton})
		if key(e.KeyArrowUp) || townPadTap(e.StandardGamepadButtonLeftTop) {
			if g.townUI.fishingFocus == 0 {
				g.townUI.fishingFocus = 1
			} else {
				g.townUI.fishingFocus = (g.townUI.fishingFocus+2)%4 + 1
			}
			return nil
		}
		if key(e.KeyArrowDown) || townPadTap(e.StandardGamepadButtonLeftBottom) {
			if g.townUI.fishingFocus == 0 {
				g.townUI.fishingFocus = 2
			} else {
				g.townUI.fishingFocus = g.townUI.fishingFocus%4 + 1
			}
			return nil
		}
		if click == 9 || ((key(e.KeyEnter) || townPadTap(e.StandardGamepadButtonRightBottom)) && g.townUI.fishingFocus == 4) {
			g.openTownAffinity()
			return nil
		}
		if click == 8 || ((key(e.KeyEnter) || townPadTap(e.StandardGamepadButtonRightBottom)) && g.townUI.fishingFocus == 3) {
			g.openTownCollectionPanel()
			return nil
		}
		if click == 6 || ((key(e.KeyEnter) || townPadTap(e.StandardGamepadButtonRightBottom)) && g.townUI.fishingFocus == 1) {
			g.townUI.bag = false
			g.townUI.pressed = 0
			g.fishingToggle()
			return nil
		}
		if click == 7 || ((key(e.KeyEnter) || townPadTap(e.StandardGamepadButtonRightBottom)) && g.townUI.fishingFocus == 2) {
			g.fishingCycleMode()
			return nil
		}
		if click == 4 || townPadTap(e.StandardGamepadButtonRightTop) {
			return f.save(g, true, false, false, g.writeRiverObserved)
		}
		if click == 5 || townPadTap(e.StandardGamepadButtonCenterLeft) {
			g.saveExit = riverSaveExit{open: true, saveBeforeExit: true}
			g.townUI.pressed = 0
			return nil
		}
		if close || bagTap || click == 1 {
			g.townUI.bag = false
			g.townUI.pressed = 0
			return nil
		}
		if key(e.KeyF1) || townPadTap(e.StandardGamepadButtonRightStick) {
			g.riverHelpFrame(true, false)
			g.townUI.pressed = 0
			return nil
		}
		dir := 0
		if key(e.KeyPageUp) || key(e.KeyArrowLeft) || townPadTap(e.StandardGamepadButtonFrontTopLeft) || click == 2 {
			dir--
		}
		if key(e.KeyPageDown) || key(e.KeyArrowRight) || townPadTap(e.StandardGamepadButtonFrontTopRight) || click == 3 {
			dir++
		}
		g.townUI.page = max(0, min((max(1, len(g.townBagItems()))-1)/8, g.townUI.page+dir))
		return nil
	}
	btn := townWorldButtons()
	click := g.townClick(append(btn[:], residentTownButton, fishTownRodHUD, fishTownModeHUD, riverMotionTownOpen))
	if click == 1 {
		in.act = true
	}
	in.fishRaw = fishingRaw(g.townUI.pressed == 0 && !g.townFishingHUDHit(g.mouseX, g.mouseY))
	switch {
	case farmToggleTap() || click == 4:
		g.openResidentOrders()
	case mapTap || click == 3:
		g.mapOpen = true
	case bagTap || click == 2:
		g.townUI.bag = true
		g.townUI.page = 0
		g.townUI.fishingFocus = 0
	case key(e.KeyF1) || click == 7 || townPadTap(e.StandardGamepadButtonRightStick):
		g.riverHelpFrame(true, false)
	case (key(e.KeyF) || click == 5) && !in.act && !in.build && in.cycle == 0 && in.number == 0:
		g.fishingToggle()
		return nil
	case (g.fishingModeTap() || click == 6) && g.fishing.selected && !in.act:
		g.fishingCycleMode()
		return nil
	default:
		if key(e.KeyF8) {
			g.toggleRiverCollision()
		}
		if click == 1 {
			in.act = true
		}
		g.fishingToolSwitch(&in, in.padDpad != 0)
		g.advanceRiverFrame()
		if err := f.save(g, false, g.frame%3600 == 0, false, g.writeRiverObserved); err != nil {
			return err
		}
		g.stepTown(in, e.IsKeyPressed(e.KeyShift))
		g.observeGardenInauguration()
		return nil
	}
	g.velocity = world.Vec{}
	g.townUI.pressed = 0
	return nil
}

func (g *riverGame) drawTownOverlay(dst *e.Image) {
	if g.mapOpen {
		g.drawTownMap(dst)
	}
	if g.townUI.bag && !g.help {
		g.drawTownBook(dst, false)
	}
	if g.help {
		g.drawTownBook(dst, true)
	}
	if g.townTrade.open {
		g.drawTownTrade(dst)
	}
	g.drawResidentOrders(dst)
	g.drawPlayerMarket(dst)
	g.drawKitchen(dst)
	g.drawOriginalSteamFX(dst)
	if g.forge.owner != nil {
		g.drawForge(dst)
	}
	g.drawFishingPanel(dst)
	g.drawCollectionPanel(dst)
	g.drawGardenBoard(dst)
	g.drawAffinity(dst)
	g.drawRiverSaveNotice(dst)
}
func (g *riverGame) drawTownBook(dst *e.Image, help bool) {
	u := g.ui
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 156})
	mocLaDraw(dst, "panel_paper", box{238, 90, 804, 540})
	mocLaDraw(dst, "panel_forest", box{250, 102, 780, 80})
	g.drawMocLaHelpControl(dst, townBookClose)
	if help {
		u.label(dst, 284, 121, "Sổ tay phố chợ", 30, farmCream)
		g.drawCurrentRiverMotion(dst, riverMotionTownHelp)
		g.drawRiverMotionStatus(dst, 287, 185, 704, bark)
		for i, line := range []string{"Đi bằng WASD, phím mũi tên hoặc cần trái. Giữ Shift để chạy.", "E / X khi đứng trước người bán để xem giá. Xem trước rồi xác nhận.", "Tiệm giống chỉ bán hạt và cám. Chợ nông sản chỉ mua đồ từ túi.", "Xu bán ở chợ nhận ngay; giỏ giao tại trại vẫn trả tiền lúc 06:00.", "F2 / LS xem đơn cư dân; F4 / LT sơ đồ; I / Menu túi và nhật ký.", "Ao cạnh chú Đức: F4 tìm ao, đứng ở bờ nam và nhìn bắc, F để nhận cần.", "Muốn về trại, đi đến biển ở lối vào rồi bấm E / X.", "F8 xem va chạm. F5 lưu tiến độ. Esc / B đóng sổ."} {
			u.fitLabel(dst, 287, 209+float64(i)*42, 704, line, 20, bark)
		}
		return
	}
	items := g.townBagItems()
	pages := max(1, (len(items)+7)/8)
	page := min(g.townUI.page, pages-1)
	u.label(dst, 282, 119, "Túi nông sản", 30, farmCream)
	u.fitLabel(dst, 608, 129, 260, fmt.Sprintf("%d xu   ·   %d vật liệu", g.s.Coins, g.s.Wood), 21, white)
	b := townCollectionButton
	fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), invGreen)
	if g.townUI.fishingFocus == 3 {
		border(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), 3, maize)
	}
	u.center(dst, float64(b.x+b.w/2), float64(b.y+9), "Bộ sưu tập", 18, white)
	b = townAffinityButton
	fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), invGreen)
	if g.townUI.fishingFocus == 4 {
		border(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), 3, maize)
	}
	u.center(dst, float64(b.x+b.w/2), float64(b.y+9), "Nhật ký cư dân", 18, white)
	g.drawFishingTownBagButtons(dst)
	for j := 0; j < 8 && page*8+j < len(items); j++ {
		id := items[page*8+j]
		x := float64(282 + 366*(j%2))
		y := float64(253 + 72*(j/2))
		fill(dst, x, y, 349, 60, invField)
		g.farmIcon(dst, id, x+28, y+28)
		u.fitLabel(dst, x+54, y+17, 224, id.Name(), 19, bark)
		u.fitLabel(dst, x+282, y+17, 57, fmt.Sprintf("×%d", g.s.BagQty(id)), 18, farmGreen)
	}
	if len(items) == 0 {
		u.center(dst, 640, 330, "Chưa có nông sản trong túi.", 24, bark)
	}
	for i, b := range []box{townBookSave, townBookExit} {
		label := []string{g.riverHint("F5 · Lưu", "Y · Lưu"), g.riverHint("Thoát game", "View · Thoát")}[i]
		fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), invGreen)
		u.center(dst, float64(b.x+b.w/2), float64(b.y+11), label, 17, white)
	}
	u.center(dst, 640, 573, fmt.Sprintf("%d / %d", page+1, pages), 20, bark)
	for i, b := range []box{townPagePrev, townPageNext} {
		if (i == 0 && page > 0) || (i == 1 && page+1 < pages) {
			fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), invGreen)
			u.center(dst, float64(b.x+b.w/2), float64(b.y)+11, []string{"‹ Trước", "Tiếp ›"}[i], 18, white)
		}
	}
}
