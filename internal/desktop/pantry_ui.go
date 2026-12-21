package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/pantry"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

type artisanView struct {
	origin                    panel
	withdraw                  pantryWithdrawView
	compost, scraps, bulk     bool
	index, count, blend, dish int
	painted, pressReady       bool
	quote, pressQuote         pantry.CompostTerms
	result                    string
	planSet                   bool
	planState                 farm.State
	plan                      pantry.Plan
}

const (
	artisanBackHit = 180 + iota
	artisanToggleHit
	artisanMinusHit
	artisanPlusHit
	artisanMakeHit
	artisanRowHit
)

func (g *Game) pantryClear() {
	v := &g.artisan
	v.painted, v.pressReady = false, false
	g.pantryWithdrawClear()
	if g.pressedButton >= artisanBackHit && g.pressedButton < artisanRowHit+pantry.RecipeCount {
		g.pressedButton = 0
	}
}

func (g *Game) pantryOpen(compost bool) {
	if compost && !pantry.NearWorkshop(&g.state) {
		g.note(g.tr("Compost is beside the farm workshop.", "Khu ủ phân ở cạnh xưởng nông trại."))
		return
	}
	origin := g.menu
	if origin == artisanPanel {
		origin = g.artisan.origin
	}
	g.artisan = artisanView{origin: origin, compost: compost, count: 1}
	g.enter(artisanPanel)
}

func (g *Game) pantryExit() {
	v := &g.artisan
	g.pantryClear()
	if v.origin == merchant {
		g.market.painted, g.market.pressReady = false, false
		g.enter(merchant)
	} else if v.origin == chest && world.ChestNear(world.Area(g.state.Area), g.state.Player) {
		g.activityClear()
		g.enter(chest)
	} else {
		g.enter(playing)
	}
}

func (g *Game) pantryPlan() pantry.Plan {
	v := &g.artisan
	if !v.planSet || v.planState != g.state || v.plan.Recipe != v.index || v.plan.Count != v.count {
		v.plan = pantry.Forecast(&g.state, v.index, v.count)
		v.planState, v.planSet = g.state, true
	}
	return v.plan
}

func (g *Game) pantryRequest() pantry.CompostRequest {
	v := &g.artisan
	r := pantry.CompostRequest{Blend: v.blend, Batches: 1}
	if v.scraps {
		spec, _ := pantry.Standard(v.dish)
		r.Dish = spec.Output
	} else if v.bulk {
		q := pantry.QuoteCompost(&g.state, r)
		r.Batches = max(1, min(5, q.MaxBatches))
	}
	return r
}

func (g *Game) pantryPaint() {
	v := &g.artisan
	if v.compost {
		v.quote = pantry.QuoteCompost(&g.state, g.pantryRequest())
	} else {
		g.pantryPlan()
		g.pantryWithdrawPaint()
	}
	v.painted = true
}

func artisanBox(w int) box    { return box{(w - 758) / 2, 62, 758, 476} }
func artisanBack(w int) box   { b := artisanBox(w); return box{b.x + 646, b.y + 18, 87, 33} }
func artisanRow(w, i int) box { b := artisanBox(w); return box{b.x + 23, b.y + 100 + i*42, 294, 35} }
func artisanMake(w int) box   { b := artisanBox(w); return box{b.x + 542, b.y + 347, 191, 40} }
func artisanToggle(w int) box { b := artisanBox(w); return box{b.x + 23, b.y + 387, 294, 34} }
func artisanQty(w int, plus bool) box {
	b := artisanBox(w)
	x := b.x + 23
	if plus {
		x += 105
	}
	return box{x, b.y + 365, 36, 32}
}
func (g *Game) artisanRows() int {
	if g.artisan.compost && !g.artisan.scraps {
		return 2
	}
	return pantry.RecipeCount
}
func (g *Game) artisanHit(x, y int) int {
	switch {
	case artisanBack(g.w).contains(x, y):
		return artisanBackHit
	case g.artisan.compost && artisanToggle(g.w).contains(x, y):
		return artisanToggleHit
	case !g.artisan.compost && pantryWithdrawBox(g.w).contains(x, y):
		return pantryWithdrawHit
	case g.artisan.compost && artisanMake(g.w).contains(x, y):
		return artisanMakeHit
	case !g.artisan.compost && artisanQty(g.w, false).contains(x, y):
		return artisanMinusHit
	case !g.artisan.compost && artisanQty(g.w, true).contains(x, y):
		return artisanPlusHit
	}
	for i := 0; i < g.artisanRows(); i++ {
		if artisanRow(g.w, i).contains(x, y) {
			return artisanRowHit + i
		}
	}
	return 0
}
func (g *Game) pantrySelected() int {
	v := &g.artisan
	if !v.compost {
		return v.index
	}
	if v.scraps {
		return v.dish
	}
	return v.blend
}
func (g *Game) pantrySelect(n int) {
	v := &g.artisan
	n = min(g.artisanRows()-1, max(0, n))
	if !v.compost {
		v.index = n
	} else if v.scraps {
		v.dish = n
	} else {
		v.blend = n
	}
	v.result = ""
	g.pantryClear()
}
func (g *Game) pantryToggle() {
	v := &g.artisan
	if !v.compost {
		return
	}
	v.scraps = !v.scraps
	v.result = ""
	g.pantryClear()
}
func (g *Game) pantryQuantity(delta int) {
	v := &g.artisan
	if v.compost {
		return
	}
	v.count = min(pantry.PreviewMax, max(1, v.count+delta))
	v.result = ""
	g.pantryClear()
}
func (g *Game) compostMake() {
	v := &g.artisan
	if !v.compost || !v.painted {
		return
	}
	q := v.quote
	g.pantryClear()
	if !q.CanMake() {
		return
	}
	if pantry.QuoteCompost(&g.state, g.pantryRequest()) != q || !pantry.MakeCompost(&g.state, q) {
		v.result = g.tr("The quote changed. Review it again.", "Dự tính đã đổi. Hãy xem lại.")
		return
	}
	switch {
	case q.Request.Dish != farm.Hands:
		v.result = fmt.Sprintf(g.tr("Recycled one dish into %d fertilizer.", "Đã ủ một món, nhận %d phân bón."), q.Out)
	case q.Lines[0].Depleted && q.Lines[1].Depleted:
		v.result = fmt.Sprintf(g.tr("Made %d fertilizer. Used the last of both crops.", "Đã ủ %d phân bón. Dùng hết cả hai nông sản."), q.Out)
	case q.Lines[0].Depleted || q.Lines[1].Depleted:
		v.result = fmt.Sprintf(g.tr("Made %d fertilizer. Used the last of one crop.", "Đã ủ %d phân bón. Dùng hết một nông sản."), q.Out)
	default:
		v.result = fmt.Sprintf(g.tr("Made %d fertilizer.", "Đã ủ được %d phân bón."), q.Out)
	}
}

func (g *Game) pantryInput(i input) error {
	v := &g.artisan
	if i.back || i.pause || i.openPantry && !v.compost || i.openCompost && v.compost {
		g.pantryExit()
		return nil
	}
	if i.openPantry || i.openCompost {
		g.pantryOpen(i.openCompost)
		return nil
	}
	if v.compost && !pantry.NearWorkshop(&g.state) {
		g.pantryExit()
		g.note(g.tr("Move closer to the farm workshop.", "Hãy đến gần xưởng nông trại."))
		return nil
	}
	if v.compost && i.compostScraps {
		g.pantryToggle()
		return nil
	}
	if v.compost && !v.scraps && v.bulk != i.bulk {
		v.bulk = i.bulk
		// A changed quantity invalidates Make, not a non-spending button.
		g.pantryClear()
	}
	browse := i.up || i.down || i.roll != 0 || !v.compost && (i.planPrev || i.planNext)
	if !v.compost {
		g.pantryWithdrawNeutral(i, browse)
	}
	if (i.click && i.release) || ((i.click || i.release || i.mouseHold) && (browse || i.ok)) {
		g.pantryClear()
		return nil
	}
	if i.click || i.release {
		h := g.artisanHit(i.mx, i.my)
		if i.click {
			g.pantryWithdrawPress(h)
			v.pressReady = h == artisanMakeHit && v.painted
			v.pressQuote = v.quote
		}
		if !g.clickButton(i, h) {
			if i.release {
				v.pressReady = false
				v.withdraw.pressReady = false
			}
			return nil
		}
		fresh := v.pressReady && v.quote == v.pressQuote
		v.pressReady = false
		switch {
		case h == artisanBackHit:
			g.pantryExit()
		case h == artisanToggleHit:
			g.pantryToggle()
		case h == artisanMinusHit:
			g.pantryQuantity(-1)
		case h == artisanPlusHit:
			g.pantryQuantity(1)
		case h == artisanMakeHit:
			if fresh {
				g.compostMake()
			}
		case h == pantryWithdrawHit:
			g.pantryWithdrawRelease(h)
		case h >= artisanRowHit:
			g.pantrySelect(h - artisanRowHit)
		}
		return nil
	}
	if i.mouseHold {
		return nil
	}
	if browse {
		if i.up != i.down || i.roll != 0 {
			d := 1
			if i.up && !i.down || i.roll < 0 {
				d = -1
			}
			n := g.artisanRows()
			g.pantrySelect((g.pantrySelected() + d + n) % n)
		} else if !v.compost && i.planPrev != i.planNext {
			d := 1
			if i.planPrev {
				d = -1
			}
			if i.bulk {
				d *= 5
			}
			g.pantryQuantity(d)
		}
		return nil
	}
	if i.ok {
		if v.compost {
			g.compostMake()
		} else {
			g.pantryWithdrawAct()
		}
	}
	return nil
}

func (g *Game) pantryStatus(status pantry.Status) string {
	switch status {
	case pantry.Ready:
		return g.tr("Ready at the workshop", "Có thể làm tại xưởng")
	case pantry.Short:
		return g.tr("Needs bag ingredients", "Túi còn thiếu nguyên liệu")
	case pantry.Locked:
		return g.tr("Upgrade required", "Cần nâng cấp")
	case pantry.OutputFull:
		return g.tr("Not enough room for output", "Túi không đủ chỗ đựng thành phẩm")
	}
	return g.tr("Unavailable", "Chưa dùng được")
}
func (g *Game) pantrySource(q pantry.Ingredient) string {
	if q.ChestCover > 0 && q.AfterChest == 0 {
		return g.tr("In chest, not in bag", "Có trong rương, chưa ở túi")
	}
	switch q.Source {
	case pantry.Bag:
		return g.tr("In bag", "Đã có trong túi")
	case pantry.Harvest:
		return g.tr("Collect ripe crops", "Thu cây đã chín")
	case pantry.Growing:
		return g.tr("Already growing", "Cây đang lớn")
	case pantry.Sow:
		return g.tr("Plant an owned seed", "Gieo hạt đang có")
	case pantry.WaitSeason:
		return fmt.Sprintf(g.tr("Planting season in %d days", "Còn %d ngày đến vụ"), q.DaysUntilSeason)
	case pantry.BuySeed:
		return g.tr("Seeds at Shop Town", "Mua hạt ở phố chợ")
	case pantry.FreePlot:
		return g.tr("Free an unlocked plot", "Chừa ô ruộng đã mở")
	case pantry.RecoverySeed:
		return g.tr("Starter seed recovery", "Hạt giống cứu trợ")
	case pantry.Collect:
		return g.tr("Collect at the pen", "Thu ở khu nuôi")
	case pantry.Producing:
		return g.tr("Fed and producing", "Đã ăn, đang cho sản phẩm")
	case pantry.Feed:
		return g.tr("Feed a hungry animal", "Cho vật nuôi ăn")
	case pantry.BuyAnimal:
		return g.tr("Livestock at Shop Town", "Mua vật nuôi ở phố chợ")
	case pantry.Unlock:
		return fmt.Sprintf(g.tr("Unlock at farm level %d", "Mở ở cấp nông trại %d"), q.UnlockLevel)
	case pantry.SowWithFertilizer:
		return g.tr("Sow with fertilizer", "Gieo và bón phân")
	case pantry.FindFeed:
		return g.tr("Find surplus suitable feed", "Tìm thức ăn phù hợp còn dư")
	case pantry.AnimalCoins:
		return fmt.Sprintf(g.tr("Livestock is %d coins short", "Mua vật nuôi: thiếu %d xu"), q.AnimalCoinGap)
	case pantry.AnimalSpace:
		return g.tr("No livestock space", "Hết chỗ nuôi")
	case pantry.TooLate:
		return g.tr("Too late to finish", "Quá muộn để hoàn thành")
	}
	return g.tr("No source forecast", "Chưa dự báo được nguồn")
}

func (g *Game) pantryDraw(dst *ebiten.Image) {
	v := &g.artisan
	g.pantryPaint()
	b := artisanBox(g.w)
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	fill(dst, 0, 0, float64(g.w), float64(g.h), rgb{30, 39, 30, 155})
	fill(dst, x+5, y+6, w, h, rgb{30, 42, 31, 150})
	fill(dst, x, y, w, h, cream)
	border(dst, x, y, w, h, 3, deep)
	fill(dst, x+18, y+17, 5, 48, gold)
	eyebrow := g.tr("FARM LEDGER  /  WORKSHOP", "SỔ NÔNG TRẠI  /  XƯỞNG")
	if !v.compost && v.withdraw.shown.Status != pantry.WithdrawUnavailable && v.withdraw.shown.Status != pantry.WithdrawRemote {
		eyebrow = g.tr("FARM LEDGER  /  FARMHOUSE CHEST", "SỔ NÔNG TRẠI  /  RƯƠNG NHÀ")
	}
	g.label(dst, x+31, y+16, eyebrow, 11, wood)
	title := g.tr("Pantry forecast", "Dự toán nguyên liệu")
	sub := g.tr("Preview only. Chest stock isn't in your bag.", "Chỉ xem. Đồ trong rương chưa có trong túi.")
	if !v.compost && v.withdraw.shown.Status != pantry.WithdrawUnavailable && v.withdraw.shown.Status != pantry.WithdrawRemote {
		title = g.tr("Pantry by the farmhouse chest", "Nguyên liệu bên rương nông trại")
		sub = g.tr("Confirm a pickup to move only missing ingredients. It never crafts.", "Xác nhận chỉ để lấy phần thiếu. Không tự chế biến.")
	}
	if v.compost {
		title = g.tr("Compost at the workshop", "Ủ phân tại xưởng")
		sub = g.tr("Only Make spends bag items. It gives no coins.", "Chỉ nút Ủ mới dùng đồ trong túi. Không nhận xu.")
		if v.scraps {
			title = g.tr("Compost kitchen scraps", "Ủ đồ ăn dư")
		}
	}
	g.label(dst, x+31, y+34, title, 23, deep)
	g.fitLabel(dst, x+24, y+70, 704, sub, 15, wood)
	button := func(r box, label string, on bool) {
		c, tc := track, deep
		if on {
			c, tc = deep, cream
		}
		fill(dst, float64(r.x), float64(r.y), float64(r.w), float64(r.h), c)
		g.center(dst, float64(r.x+r.w/2), float64(r.y)+(float64(r.h)-17)/2, label, 15, tc)
	}
	button(artisanBack(g.w), g.tr("Back", "Quay lại"), true)
	for i := 0; i < g.artisanRows(); i++ {
		r := artisanRow(g.w, i)
		rx, ry := float64(r.x), float64(r.y)
		c, tc := track, deep
		selected := i == g.pantrySelected()
		if selected {
			c, tc = deep, cream
		}
		fill(dst, rx, ry, float64(r.w), float64(r.h), c)
		if selected {
			fill(dst, rx+2, ry+3, 3, float64(r.h-6), gold)
		}
		item, label := farm.Hands, ""
		if v.compost && !v.scraps {
			label = g.tr("Field Mulch", "Phân ủ ruộng")
			if i == 1 {
				label = g.tr("Orchard Compost", "Phân ủ vườn")
			}
		} else if spec, ok := pantry.Standard(i); ok {
			item, label = spec.Output, g.item(spec.Output)
		}
		gap := g.itemImages.Caption(dst, item, rx+12, ry+9, g.measure(label, 16), 268, g.highContrast)
		g.fitLabel(dst, rx+12+gap, ry+8, 268-gap, label, 16, tc)
	}
	fill(dst, x+329, y+99, 1, 322, trackDark)

	if v.compost {
		q := v.quote
		label := g.tr("Crop compost", "Ủ nông sản")
		if !v.scraps {
			label = g.tr("Kitchen scraps", "Đồ ăn dư")
		}
		button(artisanToggle(g.w), label, false)
		button(artisanMake(g.w), g.tr("Make", "Ủ phân"), q.CanMake())
		g.fitLabel(dst, x+344, y+104, 386, fmt.Sprintf(g.tr("%d batch(es)  ·  +%d fertilizer", "%d mẻ  ·  +%d phân bón"), q.Request.Batches, q.Out), 18, deep)
		g.fitLabel(dst, x+344, y+132, 386, fmt.Sprintf(g.tr("Bag fertilizer: %d / %d  ·  Max batches: %d", "Phân trong túi: %d / %d  ·  Tối đa: %d mẻ"), q.FertilizerBefore, farm.InventoryLimit, q.MaxBatches), 14, wood)
		for i, m := range q.Lines {
			if m.Item == farm.Hands {
				continue
			}
			top := y + 168 + float64(66*i)
			fill(dst, x+342, top, 391, 57, track)
			label := g.item(m.Item)
			gap := g.itemImages.Caption(dst, m.Item, x+354, top+9, g.measure(label, 16), 360, g.highContrast)
			g.fitLabel(dst, x+354+gap, top+8, 360-gap, label, 16, deep)
			line := fmt.Sprintf(g.tr("Bag %d   ·   Use %d   ·   Left %d", "Túi %d   ·   Dùng %d   ·   Còn %d"), m.Have, m.Needed, m.Remaining)
			if m.Short > 0 {
				line = fmt.Sprintf(g.tr("Bag %d   ·   Need %d   ·   Short %d", "Túi %d   ·   Cần %d   ·   Thiếu %d"), m.Have, m.Needed, m.Short)
			}
			if m.Depleted {
				line += g.tr("  (last stock)", "  (dùng hết)")
			}
			g.fitLabel(dst, x+354, top+31, 366, line, 14, wood)
		}
		if q.RoomRequired > 0 {
			g.fitLabel(dst, x+344, y+302, 386, fmt.Sprintf(g.tr("Free %d fertilizer space in your bag.", "Chừa %d chỗ đựng phân bón trong túi."), q.RoomRequired), 15, deep)
		} else {
			g.fitLabel(dst, x+344, y+302, 386, fmt.Sprintf(g.tr("Gross market: inputs %d, output %d coins.", "Giá chợ ước tính: đầu vào %d, đầu ra %d xu."), q.InputMarket, q.OutputMarket), 14, wood)
		}
		g.fitLabel(dst, x+344, y+399, 385, v.result, 14, deep)
	} else {
		p := v.plan
		button(artisanQty(g.w, false), "−", v.count > 1)
		button(artisanQty(g.w, true), "+", v.count < pantry.PreviewMax)
		g.center(dst, x+93, y+373, fmt.Sprintf("%d", v.count), 16, deep)
		g.fitLabel(dst, x+176, y+374, 140, g.tr("Preview batches", "Mẻ xem trước"), 14, wood)
		status := g.pantryStatus(p.Status)
		if q := v.withdraw.review.Quote(); q.Status == pantry.WithdrawReady && q == v.withdraw.shown {
			status = fmt.Sprintf(g.tr("Review pickup · %d items for %d batches", "Xem trước · Lấy %d nguyên liệu cho %d mẻ"), q.Total, q.Batches)
		}
		g.fitLabel(dst, x+344, y+102, 386, status, 18, deep)
		g.fitLabel(dst, x+344, y+127, 386, fmt.Sprintf(g.tr("Bag max %d · workshop batch %d · room %d", "Túi làm tối đa %d · mẻ xưởng %d · trống %d"), p.MaxBatches, p.WorkshopBatch, p.OutputRoom), 14, wood)
		for i, q := range p.Ingredients {
			if q.Item == farm.Hands {
				continue
			}
			top := y + 152 + float64(i*57)
			fill(dst, x+342, top, 391, 50, track)
			item := g.item(q.Item)
			gap := g.itemImages.Caption(dst, q.Item, x+352, top+7, g.measure(item, 15), 143, g.highContrast)
			g.fitLabel(dst, x+352+gap, top+6, 143-gap, item, 15, deep)
			source := g.pantrySource(q)
			stock := fmt.Sprintf(g.tr("Need %d · bag %d · chest %d/%d · short %d", "Cần %d · túi %d · rương %d/%d · thiếu %d"), q.Need, q.Bag, q.ChestCover, q.Chest, q.AfterChest)
			reviewSource, reviewStock, reviewed := g.pantryWithdrawLine(q)
			if reviewed {
				source, stock = reviewSource, reviewStock
			}
			sourceInk := wood
			if reviewed {
				sourceInk = deep
			}
			g.fitLabel(dst, x+500, top+6, 226, source, 14, sourceInk)
			g.fitLabel(dst, x+352, top+28, 215, stock, 13, deep)
			eta := ""
			if q.Ready > 0 || q.Working > 0 {
				eta = fmt.Sprintf(g.tr("Ready %d, working %d", "Sẵn %d, đang %d"), q.Ready, q.Working)
			}
			if q.Next.Day > 0 {
				eta = fmt.Sprintf(g.tr("ETA day %d %d:%02d", "Dự kiến ngày %d %d:%02d"), q.Next.Day, q.Next.Second/60, q.Next.Second%60)
			}
			if !reviewed {
				g.fitLabel(dst, x+574, top+28, 153, eta, 13, wood)
			}
		}
		c := p.Capacity
		top := y + 325
		add := func(line string) {
			g.fitLabel(dst, x+344, top, 386, line, 13, wood)
			top += 19
		}
		if c.CollectNeed > 0 {
			line := fmt.Sprintf(g.tr("Joint pickup: %d / %d", "Thu chung: %d / %d"), c.CollectFit, c.CollectNeed)
			if c.FertilizerGap > 0 {
				line += fmt.Sprintf(g.tr(" · Free %d fertilizer space", " · Chừa thêm %d chỗ đựng phân"), c.FertilizerGap)
			}
			add(line)
		}
		plotLine := ""
		if c.PlotNeed > 0 {
			plotLine = fmt.Sprintf(g.tr("Plots needed %d, free %d", "Cần %d ô ruộng, trống %d"), c.PlotNeed, c.PlotFree)
		}
		if c.AmendNeed > 0 {
			if plotLine != "" {
				plotLine += " · "
			}
			plotLine += fmt.Sprintf(g.tr("Late fertilizer %d/%d", "Phân gieo muộn %d/%d"), c.AmendFit, c.AmendNeed)
		}
		if plotLine != "" {
			add(plotLine)
		}
		if c.Feed.Need > 0 {
			add(fmt.Sprintf(g.tr("Feed %d/%d · held for orders %d / recipe %d", "Thức ăn %d/%d · giữ cho đơn %d / món %d"), c.Feed.Fit, c.Feed.Need, c.Feed.HeldForOrders, c.Feed.HeldForRecipe))
		}
		if c.Livestock > 0 {
			add(fmt.Sprintf(g.tr("Livestock %d coins · short %d · space gap %d", "Mua vật nuôi %d xu · thiếu %d · thiếu chỗ %d"), c.LivestockCost, c.LivestockCoinGap, c.LivestockSpaceGap))
		}
		if c.Feed.EarlierRations > 0 {
			add(fmt.Sprintf(g.tr("First feed %d earlier animal(s).", "Cần cho %d con đứng trước ăn."), c.Feed.EarlierRations))
		}
		g.pantryWithdrawDraw(dst)
	}
	fill(dst, x+23, y+428, 710, 1, trackDark)
	hint := g.tr("↑ ↓ recipe  ·  ← → batches  ·  Esc: back", "↑ ↓ công thức  ·  ← → số mẻ  ·  Esc: quay lại")
	if g.activePad {
		hint = g.tr("D-pad: recipe/batches  ·  B: back", "D-pad: công thức/số mẻ  ·  B: quay lại")
	}
	if !v.compost && v.withdraw.shown.Status == pantry.WithdrawReady {
		hint = g.tr("↑↓ recipe · ←→ batches · Enter: pickup · Esc: back", "↑↓ công thức · ←→ số mẻ · Enter: lấy · Esc: quay lại")
		if g.activePad {
			hint = g.tr("D-pad: recipe/batches · A: pickup · B: back", "D-pad: công thức/số mẻ · A: lấy · B: quay lại")
		}
	}
	if v.compost {
		hint = g.tr("↑ ↓ blend  ·  Enter: Make  ·  R: mode  ·  Esc: back", "↑ ↓ loại  ·  Enter: ủ  ·  R: đổi mục  ·  Esc: quay lại")
		if g.activePad {
			hint = g.tr("D-pad: select  ·  A: Make  ·  L3: mode  ·  B: back", "D-pad: chọn  ·  A: ủ  ·  L3: đổi mục  ·  B: quay lại")
		}
		if !v.scraps {
			hint += g.tr("  ·  Shift: up to 5", "  ·  Shift: tối đa 5")
			if g.activePad {
				hint = g.tr("D-pad: select  ·  RT: up to 5  ·  A: Make  ·  L3: mode  ·  B: back", "D-pad: chọn  ·  RT: tối đa 5  ·  A: ủ  ·  L3: đổi mục  ·  B: quay lại")
			}
		}
	}
	g.fitLabel(dst, x+24, y+440, 706, hint, 14, wood)
}

func (g *Game) setupPantrySmoke(scene string) error {
	if !g.opt.Smoke {
		return fmt.Errorf("artisan fixtures require smoke mode")
	}
	g.state.Area = farm.Farm
	g.state.Player = world.ProcessPos
	g.state.Level = 2
	switch scene {
	case "pantry":
		g.state.Animals[0] = farm.Animal{Kind: farm.Cow, Progress: 1}
		g.state.Animals[1] = farm.Animal{Kind: farm.Chicken, Progress: 1}
		g.state.Inv[farm.Fertilizer] = farm.InventoryLimit - 1
		g.pantryOpen(false)
		g.artisan.index = 1
	case "pantry-pickup", "pantry-pickup-review":
		g.state.Player, g.state.Level = world.ChestPos, 4
		g.state.Inv[farm.Wool], g.state.Inv[farm.Wheat], g.state.Inv[farm.Honey] = 1, 2, 1
		g.state.Stash[farm.Wool], g.state.Stash[farm.Wheat], g.state.Stash[farm.Honey] = 4, 7, 4
		g.pantryOpen(false)
		g.artisan.index, g.artisan.count = 2, 2
		g.artisan.withdraw.smokeReview = scene == "pantry-pickup-review"
	case "compost", "compost-scraps":
		g.state.Inv[farm.Wheat], g.state.Inv[farm.Berry] = 2, 3
		g.state.Inv[farm.Melon], g.state.Inv[farm.Pumpkin] = 1, 1
		g.state.Inv[farm.Bread], g.state.Inv[farm.Cheese] = 1, 2
		g.pantryOpen(true)
		g.artisan.scraps = scene == "compost-scraps"
	default:
		return fmt.Errorf("unknown artisan fixture %q", scene)
	}
	return nil
}
