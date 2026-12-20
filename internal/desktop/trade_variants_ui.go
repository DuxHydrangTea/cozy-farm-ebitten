package desktop

import (
	"fmt"
	"strings"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

type tradeVariantsUI struct {
	model        trade.Variants
	shown, press trade.BuybackQuote
	painted      bool
	pressed      int
}

const (
	vaFilter = 713 + iota
	vaSpare
	vaBuyback
	vaConfirm
)

func (g *Game) counterRows() []trade.Offer {
	v := &g.market
	return v.variants.model.Options(&g.state, v.counter, v.batch)
}
func (g *Game) counterApply(o trade.Offer) (trade.Receipt, bool) {
	var sponsored trade.CourierDeed
	if o.Key == "courier-deed" {
		sponsored = trade.CourierDeedQuote(&g.state)
	}
	r, ok := g.market.variants.model.Apply(&g.state, o)
	if ok && sponsored.Item > 0 {
		g.journalSponsor(sponsored.Item, sponsored.OrderUnits)
	}
	g.market.variants.painted = false
	g.market.variants.pressed = 0
	return r, ok
}
func (g *Game) tradeVariantClear() {
	v := &g.market.variants
	v.model.Buyback.Cancel()
	v.painted = false
	v.pressed = 0
	if g.pressedButton >= vaFilter && g.pressedButton <= vaConfirm {
		g.pressedButton = 0
	}
}
func (g *Game) variantRect(id int, b box) box {
	switch id {
	case vaFilter:
		return box{b.x + 366, b.y + 51, 133, 24}
	case vaSpare:
		return box{b.x + 509, b.y + 51, 166, 24}
	case vaBuyback:
		return box{b.x + 366, b.y + 207, 143, 25}
	case vaConfirm:
		return box{b.x + 519, b.y + 207, 156, 25}
	}
	return box{}
}
func (g *Game) variantPaint() {
	v := &g.market.variants
	if g.menu != merchant || g.market.counter != trade.Market {
		v.painted = false
		return
	}
	v.shown = v.model.Buyback.Quote(&g.state)
	v.painted = true
}
func (g *Game) variantEyes(which int) {
	v := &g.market.variants
	g.tradeVariantClear()
	oldItem, oldKey := g.market.quote.Item, g.market.quote.Key
	if which == vaSpare {
		v.model.Surplus = !v.model.Surplus
	} else {
		v.model.Filter = (v.model.Filter + 1) % 4
	}
	g.market.first, g.market.row = 0, 0
	// Keep a still-present selected product after filter/spare toggles.
	rows := g.counterRows()
	for i, r := range rows {
		if oldItem > 0 && r.Item == oldItem && r.Key == oldKey {
			g.market.row = i
			break
		}
	}
	g.shopNormalize(rows)
	g.market.painted = false
	g.market.result = ""
}
func (g *Game) variantPress() {
	v := &g.market.variants
	if !v.painted || v.shown.Item == 0 {
		return
	}
	r, _ := v.model.Buyback.Press(&g.state, v.shown)
	g.market.result = g.variantMessage(r.Message)
	// A second activation must use the freshly painted confirmation and
	// current balances, never a held command or the frozen sale row.
	v.painted = false
	g.market.painted = false
}
func (g *Game) tradeVariantInput(i input) bool {
	if g.menu != merchant || g.market.counter != trade.Market {
		return false
	}
	v := &g.market.variants
	if i.marketFilter || i.marketSpare || i.marketBuyback {
		if i.click || i.release || i.mouseHold || i.up || i.down || i.roll != 0 || i.batchEdge || i.ok || i.interact || flag(i.marketFilter)+flag(i.marketSpare)+flag(i.marketBuyback) > 1 {
			g.tradeVariantClear()
			g.market.painted = false
			return true
		}
		if i.marketFilter {
			g.variantEyes(vaFilter)
		} else if i.marketSpare {
			g.variantEyes(vaSpare)
		} else {
			g.variantPress()
		}
		return true
	}
	if i.click || i.release {
		ids := []int{vaFilter, vaSpare}
		if v.shown.Item != 0 {
			if v.model.Buyback.Armed() {
				ids = append(ids, vaConfirm)
			} else {
				ids = append(ids, vaBuyback)
			}
		}
		mark := 0
		b := g.shopRect()
		for _, h := range ids {
			if g.variantRect(h, b).contains(i.mx, i.my) {
				mark = h
				break
			}
		}
		if mark != 0 || v.pressed != 0 {
			if i.ok || i.interact || i.click && i.release {
				g.tradeVariantClear()
				g.market.painted = false
				return true
			}
			if i.click {
				v.pressed = mark
				v.press = v.shown
				_ = g.clickButton(i, mark)
				return true
			}
			old := v.pressed
			v.pressed = 0
			if !g.clickButton(i, mark) || mark != old {
				return true
			}
			switch mark {
			case vaFilter, vaSpare:
				g.variantEyes(mark)
			case vaBuyback, vaConfirm:
				if v.press == v.shown {
					g.variantPress()
				} else {
					g.tradeVariantClear()
				}
			}
			return true
		}
	}
	if i.up || i.down || i.roll != 0 || i.batchEdge || i.ok || i.interact || i.openInsight || i.commerceShortcut || i.click {
		if v.model.Buyback.Armed() {
			g.tradeVariantClear()
		}
	}
	return false
}
func (g *Game) variantTitle(o trade.Offer) (string, bool) {
	if o.Key != "courier-deed" {
		return "", false
	}
	q := trade.CourierDeedQuote(&g.state)
	return fmt.Sprintf(g.tr("Deed + Courier · save %d", "Chứng thư + giao hàng · bớt %d xu"), q.Discount), true
}
func (g *Game) variantDetail(o trade.Offer) (string, bool) {
	switch o.Key {
	case "sell":
		if !g.market.variants.model.Surplus {
			return "", false
		}
		a := trade.MarketKeep(&g.state, o.Item)
		return fmt.Sprintf(g.tr("Spare %d · Hold %d · %d coins each", "Dư %d · Giữ %d · %d xu mỗi món"), a.Spare, a.Deed+a.Recipe+a.Starter+a.Courier, o.Unit), true
	case "courier-deed":
		q := trade.CourierDeedQuote(&g.state)
		parts := []string{}
		for i, n := range q.Needs {
			if n > 0 {
				parts = append(parts, fmt.Sprintf("%d %s", n, g.item(i)))
			}
		}
		return strings.Join(parts, " + "), true
	}
	return "", false
}
func (g *Game) variantMessage(msg string) string {
	switch msg {
	case trade.DeedClaimed:
		return g.tr(msg, "Đã dùng đơn giao hàng hôm nay.")
	case "Deed upgraded with today's Courier delivery.":
		return g.tr(msg, "Đã mua chứng thư bằng đơn giao hàng hôm nay.")
	case "No unreserved stock":
		return g.tr(msg, "Không còn hàng dư.")
	case "Last Market sale bought back.":
		return g.tr(msg, "Đã mua lại lô vừa bán.")
	case "Review the last sale before buying it back.":
		return g.tr(msg, "Kiểm tra lô vừa bán trước khi mua lại.")
	}
	return g.localized(msg)
}
func (g *Game) tradeVariantDraw(s *ebiten.Image, b box) {
	if g.market.counter != trade.Market {
		return
	}
	v := &g.market.variants
	g.variantPaint()
	btn := func(h int, str string, on bool) {
		r := g.variantRect(h, b)
		bg, fg := trackDark, deep
		if on {
			bg, fg = deep, cream
		}
		fill(s, float64(r.x), float64(r.y), float64(r.w), float64(r.h), bg)
		g.fitLabel(s, float64(r.x+7), float64(r.y+5), float64(r.w-14), str, 13, fg)
	}
	labels := []string{g.tr("All", "Tất cả"), g.tr("Harvest", "Nông sản"), g.tr("Pen goods", "Chăn nuôi"), g.tr("Prepared", "Chế biến")}
	filter := max(0, min(3, int(v.model.Filter)))
	key := "F / "
	spareKey := "R / "
	if g.activePad {
		key = "LB / "
		spareKey = "LT / "
	}
	btn(vaFilter, key+labels[filter], filter != 0)
	txt := g.tr("Spare only: off", "Chỉ hàng dư: tắt")
	if v.model.Surplus {
		txt = g.tr("Spare only: on", "Chỉ hàng dư: bật")
	}
	btn(vaSpare, spareKey+txt, v.model.Surplus)
	q := v.shown
	if q.Item == 0 {
		return
	}
	back := g.tr("Backspace: buy back", "Backspace: mua lại")
	confirm := g.tr("Confirm buyback", "Xác nhận mua lại")
	if g.activePad {
		back = g.tr("L3: buy back", "L3: mua lại")
		confirm = g.tr("L3: confirm", "L3: xác nhận")
	}
	if v.model.Buyback.Armed() {
		btn(vaConfirm, confirm, true)
	} else {
		btn(vaBuyback, back, q.Reason == "")
	}
	line := fmt.Sprintf(g.tr("%d %s · %d coins", "%d %s · %d xu"), q.Count, g.item(q.Item), q.Total)
	if q.Reason != "" {
		line += " · " + g.variantMessage(q.Reason)
	}
	g.fitLabel(s, float64(b.x+366), float64(b.y+233), 310, line, 12, deep)
}
func (g *Game) setupTradeVariantSmoke(scene string) error {
	g.state.Day = 2
	g.state.Area = farm.Town
	c := trade.Market
	if scene == "courier-deed" {
		c = trade.Land
		g.state.Coins = 144
		g.state.Inv[farm.Wheat] = 7
		g.state.Inv[farm.Egg] = 2
	} else if scene == "market-buyback" {
		g.state.Inv[farm.Egg] = 5
	} else if scene == "market-spare" {
		g.state.Inv[farm.Wheat] = 12
	} else {
		return fmt.Errorf("unknown counter variant %s", scene)
	}
	g.state.Player = world.Stalls[c]
	if e := g.step(input{slot: -1, interact: true}); e != nil {
		return e
	}
	if g.menu != merchant || g.market.counter != c {
		return fmt.Errorf("counter variant failed real venue entry")
	}
	switch scene {
	case "courier-deed":
		rows := g.counterRows()
		for i, o := range rows {
			if o.Key == "courier-deed" && o.Reason == "" {
				g.market.row = i
				return nil
			}
		}
		return fmt.Errorf("missing discounted combined deed")
	case "market-spare":
		if e := g.step(input{slot: -1, marketSpare: true}); e != nil {
			return e
		}
		if !g.market.variants.model.Surplus || trade.MarketKeep(&g.state, farm.Wheat).Spare != 2 {
			return fmt.Errorf("surplus not selected")
		}
	case "market-buyback":
		rows := g.counterRows()
		if len(rows) == 0 || rows[0].Item != farm.Egg {
			return fmt.Errorf("fixture sale missing")
		}
		g.offerPaint(rows)
		if e := g.step(input{slot: -1, ok: true}); e != nil {
			return e
		}
		g.variantPaint()
		if e := g.step(input{slot: -1, marketBuyback: true}); e != nil {
			return e
		}
		if !g.market.variants.model.Buyback.Armed() {
			return fmt.Errorf("buyback fixture should preview, not debit")
		}
	}
	return nil
}
