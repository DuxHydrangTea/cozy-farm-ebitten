package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

const parcelSwitchID = 818

func (g *Game) parcelRect() box { return box{g.w/2 - 350 + 27, 78 + 142, 293, 36} }
func (g *Game) parcelChange(delta int) {
	g.commerceReset()
	p := &g.commerce
	p.parcelMode = orders.NextCourier(g.state.Level, p.parcelMode, delta)
	p.mixed = false
	p.row = g.commerceAction()
}
func (g *Game) parcelInput(i input) bool {
	if g.menu != courier {
		return false
	}
	v := &g.commerce
	if i.bagLeft || i.bagRight || i.parcelMix {
		if i.click || i.release || i.mouseHold || i.ok || i.interact || i.up || i.down || (i.parcelMix && (i.bagLeft || i.bagRight)) {
			g.commerceReset()
			return true
		}
		if i.parcelMix {
			if v.parcelMode == orders.CropOrder {
				g.commerceReset()
				v.mixed = !v.mixed
			}
			return true
		}
		d := flag(i.bagRight) - flag(i.bagLeft)
		if d != 0 {
			g.parcelChange(d)
		} else {
			g.commerceReset()
		}
		return true
	}
	if i.click || i.release {
		if g.parcelRect().contains(i.mx, i.my) || g.pressedButton == parcelSwitchID {
			id := 0
			if g.parcelRect().contains(i.mx, i.my) {
				id = parcelSwitchID
			}
			if i.ok || i.interact || i.click && i.release {
				g.commerceReset()
				return true
			}
			if g.clickButton(i, id) {
				g.parcelChange(1)
			}
			return true
		}
	}
	return false
}
func (g *Game) parcelReady(s commerceStamp) bool {
	if !orders.AtMarket(&g.state) {
		return false
	}
	if g.commerce.parcelMode == orders.CropOrder {
		return s.order.Status == orders.Ready && !s.order.BagFull
	}
	return s.parcel.Status == orders.Ready
}
func (g *Game) parcelDeliver(s commerceStamp) bool {
	if g.commerce.parcelMode == orders.CropOrder {
		return orders.Deliver(&g.state, s.order)
	}
	rec, ok := orders.DeliverParcel(&g.state, s.parcel)
	if ok {
		g.journalParcel(rec)
	}
	return ok
}
func (g *Game) parcelName(mode orders.CourierKind) string {
	switch mode {
	case orders.Breakfast:
		return g.tr("Breakfast basket", "Giỏ bữa sáng")
	case orders.Specialty:
		return g.tr("Specialty basket", "Giỏ đặc sản")
	}
	return g.tr("Daily crop request", "Đơn nông sản")
}
func (g *Game) parcelSwitchDraw(s *ebiten.Image) {
	r := g.parcelRect()
	v := &g.commerce
	bg, ink := trackDark, deep
	if g.highContrast {
		bg, ink = rgb{224, 227, 223, 255}, rgb{18, 20, 17, 255}
	}
	fill(s, float64(r.x), float64(r.y), float64(r.w), float64(r.h), bg)
	caption := fmt.Sprintf("‹  %d/%d  %s  ›", v.parcelMode+1, orders.CourierChoices(g.state.Level), g.parcelName(v.parcelMode))
	g.fitLabel(s, float64(r.x+8), float64(r.y+9), float64(r.w-16), caption, 14, ink)
	g.fitLabel(s, float64(r.x+1), float64(r.y+47), float64(r.w-1), g.tr("One shared paid delivery per day.", "Mỗi ngày chỉ giao một đơn có thưởng."), 13, wood)
	if v.parcelMode == orders.Specialty {
		g.fitLabel(s, float64(r.x+1), float64(r.y+67), float64(r.w-1), g.tr("Ingredients alternate on odd and even days.", "Đổi nguyên liệu theo ngày lẻ và ngày chẵn."), 13, wood)
	}
}
func (g *Game) parcelCard(s *ebiten.Image, p orders.Parcel, x, y float64) {
	g.fitLabel(s, x+339, y+82, 326, g.parcelName(p.Kind), 20, deep)
	if p.Goods[0] != 0 {
		for j, i := range p.Goods {
			line := fmt.Sprintf(g.tr("1 × %s  ·  Bag %d/1", "1 × %s  ·  Túi %d/1"), g.item(i), max(0, min(1, p.Stock[j])))
			dy := y + 121 + float64(j*32)
			in := g.itemImages.Caption(s, i, x+339, dy, g.measure(line, 15), 326, g.highContrast)
			g.fitLabel(s, x+339+in, dy, 326-in, line, 15, deep)
		}
		g.fitLabel(s, x+339, y+188, 326, fmt.Sprintf(g.tr("Earn %d coins · Separately: %d", "Nhận %d xu · Bán riêng: %d"), p.Reward, p.Separate), 15, wood)
	}
	state := g.tr("Ready to deliver.", "Đã sẵn sàng giao.")
	switch p.Status {
	case orders.Unavailable:
		state = fmt.Sprintf(g.tr("Requires farm level %d, from day 2.", "Cần trang trại cấp %d, từ ngày 2."), p.RequiredLevel)
	case orders.Claimed:
		state = g.tr("Already delivered today.", "Hôm nay đã giao một đơn.")
	case orders.MissingStock:
		state = g.tr("Bring both goods in the bag.", "Cần mang đủ hai món trong túi.")
	case orders.PouchFull:
		state = fmt.Sprintf(g.tr("Free %d coin space.", "Cần chỗ cho %d xu."), max(0, p.Reward+g.state.Coins-orders.CoinMax))
	}
	if !orders.AtMarket(&g.state) {
		state = g.tr("Deliver at the Harvest Market.", "Giao tại quầy chợ nông sản.")
	}
	g.fitLabel(s, x+339, y+266, 326, state, 15, deep)
}
func (g *Game) setupParcelSmoke(scene string) error {
	g.state.Area = farm.Town
	g.state.Day = 2
	g.state.Player = world.Stalls[trade.Market]
	desired := orders.Breakfast
	if scene == "courier-breakfast" {
		g.state.Level = 2
		g.state.Inv[farm.Bread], g.state.Inv[farm.Milk] = 1, 1
	} else if scene == "courier-specialty" {
		g.state.Level = 4
		g.state.Inv[farm.MoonPreserve], g.state.Inv[farm.Wool] = 1, 1
		desired = orders.Specialty
	} else {
		return fmt.Errorf("unknown parcel scene %q", scene)
	}
	if e := g.step(input{slot: -1, interact: true}); e != nil {
		return e
	}
	if g.menu != merchant || g.market.counter != trade.Market {
		return fmt.Errorf("Courier parcel fixture failed Market entry")
	}
	if e := g.step(input{slot: -1, commerceShortcut: true}); e != nil {
		return e
	}
	if e := g.step(input{slot: -1, bagRight: desired == orders.Breakfast, bagLeft: desired == orders.Specialty}); e != nil {
		return e
	}
	if g.menu != courier || g.commerce.parcelMode != desired {
		return fmt.Errorf("Courier parcel did not activate desired offer")
	}
	g.commercePaint()
	if !g.parcelReady(g.commerce.stamp) {
		return fmt.Errorf("Courier parcel fixture unexpectedly unavailable")
	}
	return nil
}
