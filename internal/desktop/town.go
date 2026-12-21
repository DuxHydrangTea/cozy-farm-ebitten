package desktop

import (
	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
	"strings"
)

type shopView struct {
	variants            tradeVariantsUI
	counter, row, first int
	batch, painted      bool
	quote               trade.Offer
	pressQuote          trade.Offer
	pressReady          bool
	result              string
}

func (g *Game) nearTarget() farm.Target {
	if g.state.Area != farm.Town {
		return g.state.Target()
	}
	t := town.KeyboardTarget(g.state.Player, g.state.Day, g.state.Clock)
	return townTarget(t)
}
func townTarget(t world.Target) farm.Target {
	kind := "none"
	switch t.Kind {
	case world.KindGate:
		kind = "gate"
	case world.KindStall:
		kind = "stall"
	case world.KindNPC:
		kind = "npc"
	case world.KindFestivalBoard:
		kind = "festival"
	}
	return farm.Target{Kind: kind, Index: t.Index}
}
func (g *Game) townPointer(p world.Vec) (farm.Target, bool) {
	var shown *[2]world.Vec
	if g.lastNPCValid {
		shown = &g.lastNPC
	}
	t, ok := town.PointerTarget(g.state.Player, p, g.state.Day, g.state.Clock, shown)
	return townTarget(t), ok
}
func (g *Game) clickButton(i input, hit int) bool {
	if i.click {
		g.pressedButton = hit
		return false
	}
	if i.release {
		ok := hit != 0 && g.pressedButton == hit
		g.pressedButton = 0
		return ok
	}
	return false
}
func (g *Game) openTown(kind string, index int) {
	if kind == "npc" {
		if index < 0 || index > 1 {
			return
		}
		g.neighborIndex = index
		g.enter(neighbor)
		g.openQuest(index)
		return
	}
	if kind == "processor" {
		index = trade.Workshop
	}
	if index < 0 || index > trade.Workshop {
		return
	}
	g.market = shopView{counter: index}
	g.enter(merchant)
}
func (g *Game) setupSmoke(scene string) error {
	if g.referenceSmoke(scene) {
		return nil
	}
	if g.setupRestSmoke(scene) {
		return nil
	}
	if g.landscapeSmoke(scene) {
		return nil
	}
	switch scene {
	case "courier-forecast", "animal-last-slot":
		return g.setupGuidanceSmoke(scene)
	case "courier-breakfast", "courier-specialty":
		return g.setupParcelSmoke(scene)
	case "profile", "profile-picker":
		return g.setupProfileSmoke(scene)
	case "focus", "focus-next", "focus-stale":
		return g.setupFocusSmoke(scene)
	case "transplant", "transplant-source", "transplant-moved":
		return g.setupTransplant(scene)
	case "market-spare", "market-buyback", "courier-deed":
		return g.setupTradeVariantSmoke(scene)
	case "", "farm":
		return nil
	case "seeds", "market":
		g.state.Area = farm.Town
		n := trade.Seeds
		if scene == "market" {
			n = trade.Market
			g.state.Inv[farm.Wheat] = 4
		}
		g.state.Player = world.Stalls[n]
	case "prefs", "contrast":
		return g.setupPrefsSmoke(scene == "contrast")
	case "health", "health-review":
		return g.setupHealthSmoke(scene)
	case "rehome":
		return g.setupRehomeSmoke()
	case "calendar", "draft", "prep", "pickup":
		return g.setupPlanningSmoke(scene)
	case "bag", "inventory":
		return g.setupBagSmoke(scene)
	case "pantry", "compost", "compost-scraps", "pantry-pickup", "pantry-pickup-review":
		return g.setupPantrySmoke(scene)
	case "weather-clear", "weather-cloudy", "weather-rain", "weather-snow", "weather-dawn", "weather-dusk", "weather-night", "weather-lanterns", "weather-town-clear", "weather-winter-clear":
		return g.setupWeather(scene)
	case "practice", "practice-field", "practice-neighbor", "practice-neighbors":
		return g.setupPracticeSmoke(scene)
	case "daybook", "daybook-summary":
		return g.setupJournalSmoke(scene == "daybook-summary")
	case "market-outlook", "land-plan":
		return g.setupInsightSmoke(scene)
	case "festival", "festival-plaza", "festival-bench", "town-corners":
		if !g.plazaSmoke(scene) {
			return fmt.Errorf("unknown Plaza scene")
		}
		return nil
	case "favor", "stories":
		return g.setupFavorSmoke(scene == "stories")
	case "studio", "studio-clean", "studio-weather", "studio-clear":
		return g.setupStudioSmoke(scene)
	case "map", "chores", "walk-route", "choreflag", "errands", "errands-best":
		if !g.navSmoke(scene) {
			return fmt.Errorf("unknown navigation scene")
		}
		return nil
	case "town-art", "town-art-hc":
		g.highContrast = scene == "town-art-hc"
		g.state.Area = farm.Town
		g.state.Clock = 140
		g.state.Player = townWeatherFoot()
		g.overview = true
		return nil
	case "pens", "pond":
		g.state.Clock = 140
		g.state.Level = 4
		g.state.Player = world.PenPos(farm.Duck)
		g.state.Player.Y += 36
		g.state.Animals[0] = farm.Animal{Kind: farm.Duck, Feed: 1}
		g.state.Animals[1] = farm.Animal{Kind: farm.Cow}
		return nil
	case "terrain":
		g.state.Clock = 140
		g.state.Level = 2
		g.state.Player = g.state.PlotPos(1)
		g.state.Player.Y += 13
		g.state.Plots[1] = farm.Plot{Crop: farm.CropWheat, Growth: .4, Fertilized: true}
		return nil
	case "trees":
		g.state.Clock = 140
		g.state.Player = world.Vec{X: 450, Y: 95}
		return nil
	case "herd":
		g.state.Clock = 140
		g.state.Level = 4
		g.state.Player = world.PenPos(farm.Chicken)
		g.state.Player.Y += 35
		for i, b := range []int{farm.Chicken, farm.Chicken, farm.Chicken, farm.Duck, farm.Cow, farm.Sheep, farm.Bee} {
			g.state.Animals[i] = farm.Animal{Kind: b, Progress: float64(i%3) * .5}
		}
		return nil
	case "crops":
		g.state.Clock = 140
		g.state.Level = 4
		g.state.Player = g.state.PlotPos(1)
		g.state.Player.Y += 13
		for i, kind := range []int{farm.CropWheat, farm.CropBerry, farm.CropPumpkin, farm.CropSunflower, farm.CropMelon, farm.CropSnowTurnip, farm.CropMoonPlum} {
			g.state.Plots[i] = farm.Plot{Crop: kind, Growth: float64(i%3) * .5, Fertilized: i%2 == 0}
		}
		return nil
	case "pair", "courier":
		pair := scene == "pair"
		if pair {
			g.state.Level = 2
			g.state.Player = world.ProcessPos
			g.state.Inv[farm.Wheat] = 4
			g.state.Inv[farm.Egg] = 5
			g.state.Inv[farm.Milk] = 3
		} else {
			g.state.Day = 2
			g.state.Area = farm.Town
			g.state.Player = world.Stalls[trade.Market]
			g.state.Inv[farm.Wheat] = 5
		}
		if err := g.step(input{slot: -1, interact: true}); err != nil {
			return err
		}
		if e := g.step(input{slot: -1, commerceShortcut: true}); e != nil {
			return e
		}
		if pair {
			if g.menu != pairBench {
				return fmt.Errorf("workshop panel did not open")
			}
			for _, row := range []int{0, 1, 2, 3, 3} {
				r := g.commerceRect(row)
				x, y := r.x+r.w/2, r.y+4
				_ = g.step(input{slot: -1, mx: x, my: y, click: true, mouseHold: true})
				_ = g.step(input{slot: -1, mx: x, my: y, release: true})
			}
		} else if g.menu != courier {
			return fmt.Errorf("courier panel did not open")
		}
		return nil
	case "chest":
		g.state.Player = world.ChestPos
		return g.step(input{slot: -1, openChest: true})
	case "pen":
		g.state.Player = world.PenPos(1)
		g.state.Inv[farm.Egg] = farm.InventoryLimit - 1
		g.state.Animals[0] = farm.Animal{Kind: 1, Progress: 1}
		g.state.Animals[1] = farm.Animal{Kind: 1, Progress: 1}
		return g.step(input{slot: -1, openCare: true})
	case "mira", "quest":
		g.state.Area = farm.Town
		g.state.Clock = 140
		p := town.Positions(g.state.Day, g.state.Clock)[0]
		g.state.Player = world.Vec{X: p.X, Y: p.Y + 20}
		if scene == "quest" {
			g.state.Quests.Refresh(g.state.Day, g.state.Level)
			q := g.state.Quests[0][0]
			g.state.Inv[q.Item] = q.Qty
			if !g.state.Quests.Accept(0, 0, g.state.Day) {
				return fmt.Errorf("synthetic quest fixture failed")
			}
		}
	default:
		return fmt.Errorf("unknown smoke scene %q", scene)
	}
	t := g.nearTarget()
	npcScene := scene == "mira" || scene == "quest"
	if npcScene && t.Kind != "npc" || !npcScene && t.Kind != "stall" {
		return fmt.Errorf("synthetic fixture %s found target %s", scene, t.Kind)
	}
	return g.step(input{slot: -1, interact: true})
}
func (g *Game) counterTitle(c int) string {
	return [...]string{g.tr("Seed counter", "Quầy hạt giống"), g.tr("Livestock", "Quầy vật nuôi"), g.tr("Land office", "Văn phòng đất"), g.tr("Market", "Chợ nông sản"), g.tr("Recipe counter", "Quầy công thức"), g.tr("Workshop", "Xưởng chế biến")}[max(0, min(5, c))]
}
func (g *Game) offerTitle(o trade.Offer) string {
	if x, ok := g.variantTitle(o); ok {
		return x
	}
	switch o.Key {
	case "keep-seed":
		return g.tr(o.Label, "Giữ hạt: "+g.item(o.Item))
	case "egg-free":
		return g.tr(o.Label, "Phô mai không trứng")
	case "faye-sale":
		return g.tr(o.Label, "Đặc sản hôm nay: "+g.item(o.Item))
	case "supply":
		return g.tr(o.Label, "Đồ tiếp tế: "+g.item(o.Item))
	case "seed-basket":
		return g.tr(o.Label, "Giỏ hạt theo mùa")
	case "seed-barter":
		return g.tr(o.Label, "Đổi lúa lấy hạt")
	case "buy-seed", "sell", "craft":
		return g.item(o.Item)
	case "buy-animal":
		switch o.Item {
		case 1:
			return g.tr(o.Label, "Gà")
		case 2:
			return g.tr(o.Label, "Vịt")
		case 3:
			return g.tr(o.Label, "Bò")
		case 4:
			return g.tr(o.Label, "Cừu")
		case 5:
			return g.tr(o.Label, "Ong")
		}
	}
	return g.localized(o.Label)
}
func (g *Game) actionTitle(o trade.Offer) string {
	if trade.LastSlotWarning(o) != farm.BeastNone {
		return g.tr("Buy · last slot", "Mua · chỗ cuối")
	}
	switch o.Key {
	case "sell", "faye-sale":
		return g.tr("Sell", "Bán")
	case "craft", "keep-seed", "egg-free":
		return g.tr("Make", "Làm")
	case "seed-barter":
		return g.tr("Exchange", "Đổi")
	case "upgrade":
		return g.tr("Buy deed", "Mua đất")
	}
	return g.tr("Confirm", "Xác nhận")
}

const marketVisible = 7

func (g *Game) shopRect() box { return box{g.w/2 - 350, 96, 700, 396} }
func (g *Game) shopHits(x, y int, rows []trade.Offer) int {
	b := g.shopRect()
	if (g.market.counter == trade.Market || g.market.counter == trade.Land) && (box{b.x + 591, b.y + 316, 84, 32}).contains(x, y) {
		return 8
	}
	if g.market.counter == trade.Workshop && (box{b.x + 591, b.y + 316, 84, 32}).contains(x, y) {
		return 7
	}
	if (g.market.counter == trade.Market || g.market.counter == trade.Workshop) && (box{b.x + 366, b.y + 316, 219, 32}).contains(x, y) {
		return 6
	}
	for n := 0; n < marketVisible && n+g.market.first < len(rows); n++ {
		if (box{b.x + 22, b.y + 78 + n*34, 327, 30}).contains(x, y) {
			return 10 + n
		}
	}
	for j, v := range []box{{b.x + 366, b.y + 247, 143, 38}, {b.x + 519, b.y + 247, 156, 38}, {b.x + 600, b.y + 17, 75, 28}, {b.x + 22, b.y + 322, 77, 26}, {b.x + 272, b.y + 322, 77, 26}} {
		if v.contains(x, y) {
			return j + 1
		}
	}
	return 0
}
func (g *Game) shopNormalize(rows []trade.Offer) {
	if len(rows) == 0 {
		g.market.row = 0
		g.market.first = 0
		return
	}
	g.market.row = max(0, min(len(rows)-1, g.market.row))
	g.market.first = max(0, min(g.market.first, len(rows)-1))
	if g.market.row < g.market.first {
		g.market.first = g.market.row
	}
	if g.market.row >= g.market.first+marketVisible {
		g.market.first = g.market.row - marketVisible + 1
	}
}
func (g *Game) offerPaint(rows []trade.Offer) {
	g.shopNormalize(rows)
	g.market.painted = false
	if len(rows) > 0 {
		g.market.quote = rows[g.market.row]
		g.market.painted = true
	}
}
func (g *Game) shopInput(i input) error {
	if i.back || i.pause {
		g.market = shopView{}
		g.enter(playing)
		return nil
	}
	if g.tradeVariantInput(i) {
		return nil
	}
	rows := g.counterRows()
	g.shopNormalize(rows)
	hit := 0
	if i.click || i.release {
		h := g.shopHits(i.mx, i.my, rows)
		if i.click {
			g.market.pressReady = h == 2 && g.market.painted
			g.market.pressQuote = g.market.quote
		}
		if g.clickButton(i, h) {
			if h == 2 && (!g.market.pressReady || g.market.pressQuote != g.market.quote) {
				g.market.painted = false
				g.market.result = g.localized("The offer changed. Review it again.")
				return nil
			}
			hit = h
		} else {
			return nil
		}
	}
	if (hit == 8 || i.openInsight) && (g.market.counter == trade.Market || g.market.counter == trade.Land) {
		g.insightOpen() // preview reads the last displayed sale before it disarms the desk
		return nil
	}
	if g.market.counter == trade.Workshop && (hit == 7 || i.openCompost || (i.compostScraps && g.activePad)) {
		g.market.painted = false
		g.pantryOpen(true)
		return nil
	}
	if i.openPantry {
		g.market.painted = false
		g.pantryOpen(false)
		return nil
	}
	if hit == 6 || i.commerceShortcut {
		if g.market.counter == trade.Market || g.market.counter == trade.Workshop {
			g.market.painted = false
			g.openCommerce(g.market.counter == trade.Workshop)
		}
		return nil
	}
	if hit == 3 {
		g.market = shopView{}
		g.enter(playing)
		return nil
	}
	if hit >= 10 {
		g.market.row = g.market.first + hit - 10
		g.market.painted = false
		g.market.result = ""
		return nil
	}
	dir := 0
	if i.up != i.down {
		if i.up {
			dir = -1
		} else {
			dir = 1
		}
	}
	if i.roll != 0 {
		dir = i.roll
	}
	if hit == 4 {
		dir = -1
	}
	if hit == 5 {
		dir = 1
	}
	if dir != 0 || (i.up && i.down) {
		g.market.row += dir
		g.shopNormalize(rows)
		g.market.painted = false
		g.market.result = ""
		return nil
	}
	if i.batchEdge || hit == 1 {
		if g.market.counter == trade.Livestock || g.market.counter == trade.Land {
			return nil
		}
		g.market.batch = !g.market.batch
		g.market.painted = false
		g.market.result = ""
		return nil
	}
	if !(i.ok || i.interact || hit == 2) || !g.market.painted {
		return nil
	}
	o := g.market.quote
	g.market.painted = false
	r, ok := g.counterApply(o)
	if !ok {
		g.market.result = g.variantMessage(r.Message)
		return nil
	}
	g.market.result = g.shopReceiptLine(r)
	return nil
}
func (g *Game) drawShop(s *ebiten.Image) {
	b := g.shopRect()
	x, y := float64(b.x), float64(b.y)
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{30, 40, 33, 145})
	fill(s, x+5, y+6, 700, 396, rgb{30, 42, 31, 150})
	fill(s, x, y, 700, 396, cream)
	border(s, x, y, 700, 396, 3, deep)
	fill(s, x+17, y+16, 4, 41, gold)
	g.label(s, x+29, y+15, g.tr("FARM LEDGER   /   COUNTER", "SỔ NÔNG TRẠI   /   QUẦY"), 11, wood)
	g.label(s, x+29, y+31, g.counterTitle(g.market.counter), 21, deep)
	g.label(s, x+366, y+28, fmt.Sprintf("%s   %d %s", g.tr("Purse", "Túi tiền"), g.state.Coins, g.tr("coins", "xu")), 16, deep)
	button := func(x, y, w, h float64, v string, primary bool) {
		c, tc := trackDark, deep
		if primary {
			c, tc = deep, cream
		}
		fill(s, x, y, w, h, c)
		g.center(s, x+w/2, y+(h-18)/2, v, 14, tc)
	}
	button(x+600, y+17, 75, 28, g.tr("Back", "Quay lại"), false)
	rows := g.counterRows()
	g.offerPaint(rows)
	for n := 0; n < marketVisible && n+g.market.first < len(rows); n++ {
		idx := n + g.market.first
		o := rows[idx]
		yy := y + 78 + float64(n*34)
		c, tc := rgb{226, 215, 183, 255}, deep
		if idx == g.market.row {
			c, tc = deep, cream
		}
		fill(s, x+22, yy, 327, 30, c)
		g.fitLabel(s, x+31, yy+6, 225, g.offerTitle(o), 15, tc)
		g.label(s, x+271, yy+7, fmt.Sprintf("×%d", o.Count), 13, tc)
		if o.Reason != "" {
			dot(s, x+334, yy+15, 3, wood)
		}
	}
	if len(rows) == 0 {
		msg := g.tr("No offers at this counter.", "Quầy hiện không có giao dịch.")
		if g.market.counter == trade.Land {
			msg = g.tr("Land fully upgraded.", "Đất đã nâng cấp tối đa.")
		}
		g.label(s, x+31, y+90, msg, 14, wood)
	}
	if len(rows) > marketVisible {
		button(x+22, y+322, 77, 26, g.tr("Prev", "Trước"), false)
		button(x+272, y+322, 77, 26, g.tr("Next", "Tiếp"), false)
	}
	if len(rows) > 0 {
		o := g.market.quote
		g.fitLabel(s, x+366, y+81, 309, g.offerTitle(o), 20, deep)
		g.fitLabel(s, x+366, y+115, 309, g.offerDetail(o), 15, wood)
		g.fitLabel(s, x+366, y+147, 309, fmt.Sprintf("%s: %d   ·   %s: %d %s", g.tr("Quantity", "Số lượng"), o.Count, g.tr("Total", "Tổng"), o.Total, g.tr("coins", "xu")), 15, deep)
		status := g.tr("Ready", "Sẵn sàng")
		if o.Reason != "" {
			status = g.variantMessage(o.Reason)
		}
		g.fitLabel(s, x+366, y+182, 309, status, 15, wood)
		if note := g.animalSlotPreview(o); note != "" {
			g.fitLabel(s, x+366, y+208, 309, note, 14, deep)
		}
		amount := g.tr("Batch: 1", "Lô: 1")
		if g.market.batch {
			amount = g.tr("Batch: up to 5", "Lô: tối đa 5")
		}
		if g.market.counter != trade.Livestock && g.market.counter != trade.Land {
			button(x+366, y+247, 143, 38, amount, false)
		}
		button(x+519, y+247, 156, 38, g.actionTitle(o), o.Reason == "")
	}
	first, second, _ := strings.Cut(g.market.result, "\n")
	g.fitLabel(s, x+366, y+294, 310, first, 14, deep)
	if second != "" {
		g.fitLabel(s, x+366, y+316, 310, second, 14, deep)
	}
	if g.market.counter == trade.Market || g.market.counter == trade.Workshop {
		ttl := g.tr("P: courier order", "P: đơn vận chuyển")
		if g.market.counter == trade.Workshop {
			ttl = g.tr("P: paired recipes", "P: ghép công thức")
		}
		if g.activePad {
			ttl = strings.Replace(ttl, "P:", "R3:", 1)
		}
		button(x+366, y+316, 219, 32, ttl, false)
		if g.market.counter == trade.Workshop {
			txt := g.tr("K: compost", "K: ủ phân")
			if g.activePad {
				txt = g.tr("L3: compost", "L3: ủ phân")
			}
			button(x+591, y+316, 84, 32, txt, false)
		}
	}
	if g.market.counter == trade.Market || g.market.counter == trade.Land {
		txt := g.tr("Tab: plan", "Tab: dự tính")
		if g.activePad {
			txt = g.tr("RB: plan", "RB: dự tính")
		}
		button(x+591, y+316, 84, 32, txt, false)
	}
	fill(s, x+19, y+355, 662, 1, trackDark)
	hint := g.tr("↑ ↓ Select    X / Shift: batch    Enter: confirm    Esc: back", "↑ ↓ Chọn    X / Shift: số lượng    Enter: xác nhận    Esc: quay lại")
	if g.activePad {
		hint = g.tr("D-pad: select    Y: batch    A: confirm    B: back", "D-pad: chọn    Y: số lượng    A: xác nhận    B: quay lại")
	}
	g.fitLabel(s, x+25, y+366, 648, hint, 13, deep)
	g.tradeVariantDraw(s, b)
}
func (g *Game) offerDetail(o trade.Offer) string {
	if x, ok := g.variantDetail(o); ok {
		return x
	}
	if !g.vi {
		return o.Detail
	}
	switch o.Key {
	case "buy-seed", "sell":
		return fmt.Sprintf("Mỗi món: %d xu   ·   Túi: %d", o.Unit, g.state.Inv[o.Item])
	case "seed-basket":
		return "3 hạt lúa mì + 2 " + g.item(o.Item)
	case "seed-barter":
		return "2 lúa mì → 1 hạt lúa mì"
	}
	detail := o.Detail
	for _, i := range []int{26, 25, 24, 23, 22, 21, 20, 19, 18, 17, 16, 15, 14, 13, 12, 11, 10, 9, 4, 3, 2, 1, 8, 7, 6, 5} {
		detail = strings.ReplaceAll(detail, farm.ItemName(i), g.item(i))
	}
	return strings.NewReplacer("Lv.", "Cấp ", "Pen ", "Chuồng ", "Market ", "Giá chợ ", "Bag:", "Túi:", " g", " xu").Replace(detail)
}
func (g *Game) drawNPCs(s *ebiten.Image) {
	for n, stall := range world.Stalls {
		p := g.camera.Screen(world.Vec{X: stall.X + 68, Y: stall.Y + 45})
		z := g.camera.Zoom
		if p.X < -40 || p.X > float64(g.w)+40 || p.Y < 0 || p.Y > float64(g.h)+50 {
			continue
		}
		fill(s, p.X-6*z, p.Y-z, 12*z, 3*z, moss)
		col := actors.MerchantColumn(g.state.Clock, n)
		if g.reduced {
			col = 0
		}
		if g.highContrast || !g.countWorld(worldMerchant, g.sprites.DrawNPC(s, n+2, p.X, p.Y, z, "south", false, col)) {
			fill(s, p.X-4*z, p.Y-8*z, 8*z, 8*z, ink)
			fill(s, p.X-5*z, p.Y-14*z, 10*z, 8*z, []rgb{leaf, clay, water, deep, gold}[n])
			fill(s, p.X-4*z, p.Y-20*z, 8*z, 7*z, track)
			fill(s, p.X-5*z, p.Y-22*z, 10*z, 3*z, wood)
		}
	}
	ps := town.Positions(g.state.Day, g.state.Clock)
	g.lastNPC = ps
	g.lastNPCValid = true
	for n, wp := range ps {
		p := g.camera.Screen(wp)
		z := g.camera.Zoom
		pose := town.PoseAt(g.state.Day, g.state.Clock, n, g.state.Player, g.menu == neighbor && g.neighborIndex == n, g.menu != playing)
		if g.reduced {
			pose.Column = 0
			pose.Moving = false
		}
		x, y := p.X, p.Y
		if x < -36 || x > float64(g.w)+36 || y < 0 || y > float64(g.h)+45 {
			continue
		}
		R := func(dx, dy, w, h float64, c rgb) { fill(s, x+dx*z, y+dy*z, w*z, h*z, c) }
		head, coat := cream, clay
		if n == 1 {
			head, coat = wood, water
		}
		shift := 0.
		if pose.Moving && pose.Column%2 == 1 {
			shift = 1
		}
		R(-6, -1, 12, 3, moss)
		if g.highContrast || !g.sprites.DrawNPC(s, n, x, y, z, pose.Facing, pose.Moving, pose.Column) {
			R(-4, -6+shift, 3, 6, ink)
			R(1, -6, 3, 6, wood)
			R(-5, -14+shift, 10, 8, coat)
			R(-4, -20+shift, 8, 7, track)
			R(-5, -22+shift, 10, 4, head)
			if pose.Facing != "north" {
				R(-2, -16+shift, 1, 1, ink)
				R(2, -16+shift, 1, 1, ink)
			}
		}
		if !g.photo.clean {
			g.center(s, x, y-32*z, town.Name(n), 12, deep)
		}
	}
}
