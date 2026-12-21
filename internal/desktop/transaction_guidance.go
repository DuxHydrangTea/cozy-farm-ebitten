package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

type courierGuideCopy struct {
	Market, Tomorrow, NextGate, Condition, Fertilizer string
}

func (g *Game) courierGuidance(shown orders.Offer) (b courierGuideCopy) {
	p := orders.Guide(&g.state, shown)
	if shown.Item != 0 {
		b.Market = fmt.Sprintf(g.tr("Same %d: Market %d / Courier %d coins", "Cùng %d món: chợ %d / đơn %d xu"), shown.Amount, p.MarketValue, shown.Coins)
	}
	if p.NextItem != 0 {
		b.Tomorrow = fmt.Sprintf(g.tr("Tomorrow: %d × %s", "Ngày mai: %d × %s"), p.NextAmount, g.item(p.NextItem))
		if g.state.Level < p.NextLevel {
			b.NextGate = fmt.Sprintf(g.tr("Requires farm level %d.", "Cần trang trại cấp %d."), p.NextLevel)
		}
	} else if g.state.Day == farm.LastDay {
		b.Tomorrow = g.tr("No later playable day.", "Không còn ngày chơi tiếp theo.")
	}
	if !orders.AtMarket(&g.state) {
		b.Condition = g.tr("Deliver at the Harvest Market counter.", "Giao tại quầy chợ nông sản.")
		return
	}
	switch shown.Status {
	case orders.Claimed:
		b.Condition = g.tr("Already delivered today.", "Hôm nay đã giao một đơn.")
	case orders.MissingStock:
		b.Condition = fmt.Sprintf(g.tr("Missing %d · up to %d in chest", "Thiếu %d · lấy được %d từ rương"), p.Missing, p.ChestTake)
	case orders.PouchFull:
		b.Condition = fmt.Sprintf(g.tr("Coin space needed: %d.", "Cần chừa chỗ cho %d xu nữa."), p.CoinSpace)
	case orders.Ready:
		if !shown.BagFull {
			b.Condition = fmt.Sprintf(g.tr("After delivery: %d left · %d coins", "Sau khi giao: còn %d · %d xu"), p.Remaining, p.Balance)
		}
	default:
		if shown.RequiredLevel > g.state.Level {
			b.Condition = fmt.Sprintf(g.tr("Today's crop requires farm level %d.", "Nông sản hôm nay cần cấp %d."), shown.RequiredLevel)
		} else if g.state.Day < 2 {
			b.Condition = g.tr("First request arrives on day 2.", "Đơn đầu tiên có vào ngày 2.")
		} else {
			b.Condition = g.tr("No crop request available today.", "Hôm nay không có đơn nông sản.")
		}
	}
	if shown.BagFull && p.FertSpace > 0 {
		b.Fertilizer = fmt.Sprintf(g.tr("Make room for %d more fertilizer.", "Cần chỗ cho %d phân bón nữa."), p.FertSpace)
	} else if shown.BagFull {
		b.Fertilizer = g.tr("No room for the fertilizer.", "Túi không đủ chỗ cho phân bón.")
	}
	return
}

func (g *Game) drawCourierGuidance(s *ebiten.Image, shown orders.Offer, x, y float64) {
	b := g.courierGuidance(shown)
	if b.Market != "" {
		g.fitLabel(s, x+27, y+217, 293, b.Market, 14, deep)
	}
	if b.Tomorrow != "" {
		g.fitLabel(s, x+27, y+250, 293, b.Tomorrow, 15, deep)
	}
	if b.NextGate != "" {
		g.fitLabel(s, x+27, y+276, 293, b.NextGate, 14, wood)
	}
	if b.Condition != "" {
		g.fitLabel(s, x+339, y+238, 326, b.Condition, 15, deep)
	}
	if b.Fertilizer != "" {
		g.fitLabel(s, x+339, y+265, 326, b.Fertilizer, 15, deep)
	}
}

func (g *Game) animalSlotPreview(o trade.Offer) string {
	if b := trade.LastSlotWarning(o); b != farm.BeastNone {
		return fmt.Sprintf(g.tr("Last space: no room left for %s.", "Chỗ cuối: sẽ hết chỗ cho %s."), g.navPen(b))
	}
	return ""
}

func (g *Game) shopReceiptLine(r trade.Receipt) string {
	if b := r.BlockedSpecies; b >= farm.Chicken && b <= farm.Bee && r.Item >= farm.Chicken && r.Item <= farm.Bee {
		return fmt.Sprintf(g.tr("Bought %s · paid %d coins.\nNo room for %s. Animal Care → Rehome.",
			"Đã mua %s · trả %d xu.\nHết chỗ cho %s. Chăm vật nuôi → Tìm nhà mới."), g.navPen(r.Item), -r.DeltaCoins, g.navPen(b))
	}
	return fmt.Sprintf("%s   x%d", g.variantMessage(r.Message), r.Count)
}

func seedLastSlotFixture(s *farm.State) {
	s.Level = 3
	s.Coins = 240
	for i := range s.Animals {
		s.Animals[i] = farm.Animal{Kind: i/5 + 1}
	}
	s.Animals[4] = farm.Animal{}
}

func (g *Game) setupGuidanceSmoke(scene string) error {
	g.state.Area = farm.Town
	c := trade.Market
	switch scene {
	case "courier-forecast":
		g.state.Day = 13
		g.state.Level = 0
		q := orders.Quote(&g.state, false)
		g.state.Inv[q.Item] = q.Amount - 2
		g.state.Stash[q.Item] = 1
	case "animal-last-slot":
		c = trade.Livestock
		seedLastSlotFixture(&g.state)
	default:
		return fmt.Errorf("unknown transaction guidance scene %q", scene)
	}
	g.state.Player = world.Stalls[c]
	if e := g.step(input{slot: -1, interact: true}); e != nil {
		return e
	}
	if g.menu != merchant || g.market.counter != c {
		return fmt.Errorf("failed transaction guidance counter entry")
	}
	if c == trade.Market {
		if e := g.step(input{slot: -1, commerceShortcut: true}); e != nil {
			return e
		}
		if g.menu != courier || g.commerce.parcelMode != orders.CropOrder {
			return fmt.Errorf("failed crop Courier entry")
		}
		g.commercePaint()
		p := orders.Guide(&g.state, g.commerce.stamp.order)
		if p.NextItem != farm.Sunflower || p.NextLevel != 3 || p.Missing != 2 || p.ChestTake != 1 {
			return fmt.Errorf("Courier fixture has wrong guidance: %+v", p)
		}
	} else {
		g.offerPaint(g.counterRows())
		if trade.LastSlotWarning(g.market.quote) != farm.Bee {
			return fmt.Errorf("Livestock fixture missing last-slot warning")
		}
	}
	return nil
}
