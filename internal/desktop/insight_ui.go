package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	o "cozyfarm.local/golang/internal/outlook"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
	"strings"
)

type counterInsight struct{ counter, item, level, mode int }

func (g *Game) insightOpen() {
	c := g.market.counter
	if g.menu != merchant || (c != trade.Market && c != trade.Land) || g.state.Area != farm.Town || world.Dist2(g.state.Player, world.Stalls[c]) > 130*130 {
		return
	}
	v := counterInsight{counter: c, item: farm.Wheat, level: min(4, g.state.Level+1)}
	if r := g.market.quote; c == trade.Market && g.market.painted && r.Key == "sell" && r.Item > 0 && r.Item < farm.NumItems && g.state.Inv[r.Item] > 0 && farm.MarketQuote(r.Item, g.state.Day) > 0 {
		v.item = r.Item
	}
	g.insight = v
	g.market.painted = false
	g.enter(insightPanel)
}
func (g *Game) insightHit(n int) box {
	x := (g.w - 786) / 2
	switch n {
	case 1:
		return box{x + 682, 77, 82, 34}
	case 2:
		return box{x + 22, 133, 49, 34}
	case 3:
		return box{x + 714, 133, 49, 34}
	case 4:
		return box{x + 475, 77, 186, 34}
	}
	if n >= 11 && n <= 14 {
		return box{x + 20 + (n-11)*187, 132, 180, 36}
	}
	return box{}
}
func (g *Game) insightInput(i input) error {
	v := &g.insight
	if i.openInsight || i.back || i.pause {
		g.enter(merchant)
		g.market.painted = false
		return nil
	}
	if i.save || i.load {
		return nil
	}
	var hit int
	for _, btn := range []int{1, 2, 3, 4, 11, 12, 13, 14} {
		if v.counter == trade.Market && btn > 10 || v.counter == trade.Land && btn >= 2 && btn <= 4 {
			continue
		}
		if g.insightHit(btn).contains(i.mx, i.my) {
			hit = btn
			break
		}
	}
	clicked := g.clickButton(i, hit)
	if clicked && hit == 1 {
		g.enter(merchant)
		g.market.painted = false
		return nil
	}
	dir := 0
	if i.up || i.bagLeft || i.roll > 0 || clicked && hit == 2 {
		dir = -1
	} else if i.down || i.bagRight || i.roll < 0 || clicked && hit == 3 {
		dir = 1
	}
	if v.counter == trade.Market {
		if clicked && hit == 4 || i.insightLot {
			v.mode = (v.mode + 1) % 3
			return nil
		}
		if dir != 0 {
			items := o.Catalog()
			ix := 0
			for j, k := range items {
				if k == v.item {
					ix = j
					break
				}
			}
			v.item = items[(ix+dir+len(items))%len(items)]
		}
	} else {
		if clicked && hit >= 11 && hit <= 14 {
			v.level = hit - 10
		} else {
			v.level = max(1, min(4, v.level+dir))
		}
	}
	return nil
}
func (g *Game) insightDraw(s *ebiten.Image) {
	v := g.insight
	x := float64((g.w - 786) / 2)
	y := float64(60)
	paper, ink, minor, accent := cream, deep, wood, maize
	if g.highContrast {
		paper, ink, minor, accent = white, deep, deep, white
	}
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{22, 33, 26, 165})
	fill(s, x, y, 786, 483, paper)
	border(s, x, y, 786, 483, 2, ink)
	line := func(dx, dy, w float64, msg string, size int) { g.fitLabel(s, x+dx, y+dy, w, msg, float64(size), ink) }
	_ = minor
	button := func(id int, msg string, sel bool) {
		b := g.insightHit(id)
		xx, yy, ww, hh := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		col := mint
		if sel {
			col = accent
		}
		fill(s, xx, yy, ww, hh, col)
		border(s, xx, yy, ww, hh, 1, ink)
		if sel {
			fill(s, xx+2, yy+4, 3, hh-8, ink)
		}
		g.fitLabel(s, xx+9, yy+8, ww-16, msg, 14, ink)
	}
	button(1, g.tr("Back", "Trở về"), false)
	if v.counter == trade.Market {
		m := o.Market(&g.state, v.item, v.mode)
		if m.Count == 0 {
			return
		}
		line(22, 20, 440, g.tr("MARKET  /  PRICE OUTLOOK", "CHỢ  /  DỰ BÁO GIÁ BÁN"), 23)
		button(2, "<", false)
		button(3, ">", false)
		names := []string{g.tr("Whole bag", "Cả túi"), g.tr("One item", "Một món"), g.tr("Up to five", "Tối đa năm")}
		button(4, g.tr("Lot: ", "Lô: ")+names[v.mode], false)
		title := g.item(v.item)
		gap := g.itemImages.Caption(s, v.item, x+87, y+82, g.measure(title, 20), 430, g.highContrast)
		line(88+gap, 81, 480-gap, fmt.Sprintf("%s  ·  %s %d", title, g.tr("In bag", "Trong túi"), m.Bag), 20)
		cols := float64(738) / 7
		for j, row := range m.Days[:m.Count] {
			xx := x + 24 + cols*float64(j)
			bg := mint
			if j == m.Best {
				bg = accent
			}
			fill(s, xx, y+138, cols-5, 135, bg)
			border(s, xx, y+138, cols-5, 135, 1, ink)
			g.fitLabel(s, xx+8, y+151, cols-18, fmt.Sprintf("%s %d", g.tr("Day", "Ngày"), row.Day), 14, ink)
			g.fitLabel(s, xx+8, y+179, cols-18, fmt.Sprintf("%d %s", row.Unit, g.tr("coins", "xu")), 18, ink)
			h := 36 * float64(row.Unit) / float64(m.Days[m.Best].Unit)
			fill(s, xx+10, y+245-h, cols-26, h, deep)
			if row.Unit == m.Days[m.Best].Unit {
				g.fitLabel(s, xx+7, y+251, cols-14, g.tr("★ BEST", "★ NHẤT"), 12, ink)
			}
		}
		today, best, fit := m.Days[0], m.Days[m.Best], m.Days[m.WalletBest]
		line(24, 289, 736, fmt.Sprintf(g.tr("Lot of %d: gross %d today, %d at the peak (day %d).", "Lô %d món: hôm nay %d xu, giá đỉnh %d xu (ngày %d)."), m.Quantity, m.TodayValue, m.BestValue, best.Day), 18)
		line(24, 327, 736, fmt.Sprintf(g.tr("With this purse: %d fit today (%d coins). Best feasible: day %d, %d for %d.", "Ví hiện tại: hôm nay bán được %d món (%d xu). Thu cao nhất ngày %d: %d món = %d xu."), today.Fit, today.Payout, fit.Day, fit.Fit, fit.Payout), 16)
		if m.Crop > 0 {
			msg := g.tr("Already-harvested crops may be sold in any season.", "Nông sản đã thu hoạch có thể bán quanh năm.")
			switch {
			case g.state.Level < m.PlantLevel:
				msg += fmt.Sprintf(g.tr(" Sowing needs level %d.", " Gieo cần cấp %d."), m.PlantLevel)
			case m.DaysToSow < 0:
				msg += g.tr(" No later sowing date.", " Không còn ngày gieo.")
			case m.DaysToSow > 0:
				msg += fmt.Sprintf(g.tr(" Sowing opens in %d days.", " Có thể gieo sau %d ngày."), m.DaysToSow)
			default:
				msg += g.tr(" Sowing is open today.", " Hôm nay có thể gieo.")
			}
			line(24, 365, 736, msg, 15)
		}
		line(24, 431, 734, g.tr("Arrows: item  ·  Q / lot button: size  ·  No sales, trades or Courier claims here.", "Mũi tên: đổi món  ·  Q / nút Lô: số lượng  ·  Chỉ xem, không bán hay giao đơn."), 14)
	} else {
		l := o.Land(&g.state, v.level)
		if !l.Valid {
			return
		}
		line(22, 20, 610, g.tr("LAND OFFICE  /  DEED PLAN", "QUẦY ĐẤT  /  KẾ HOẠCH NÂNG CẤP"), 23)
		for k := 1; k <= 4; k++ {
			badge := g.tr("Later", "Về sau")
			if k <= g.state.Level {
				badge = g.tr("Owned", "Đã có")
			} else if k == g.state.Level+1 {
				badge = g.tr("Next", "Kế tiếp")
			}
			button(10+k, fmt.Sprintf("%s %d · %s", g.tr("Level", "Cấp"), k, badge), k == v.level)
		}
		line(24, 128, 736, fmt.Sprintf(g.tr("Remaining deed cost: %d coins  ·  Short: %d", "Tổng tiền mua đất còn lại: %d xu  ·  Thiếu: %d"), l.CoinCost, l.CoinGap), 19)
		line(24, 164, 735, fmt.Sprintf(g.tr("Plots %d → %d     Wheat %d → %d daylight seconds     Shared animal capacity %d → %d", "Ô ruộng %d → %d     Lúa mì %d → %d giây sáng     Sức chứa chung %d → %d con"), l.PlotsNow, l.PlotsTarget, l.WheatNow, l.WheatTarget, l.AnimalsNow, l.AnimalsTarget), 17)
		line(24, 195, 732, g.tr("Selected deed: bag / required | available from Chest | still to find", "Giấy đất đang chọn: túi / cần  |  có thể lấy từ rương  |  còn phải tìm"), 14)
		for j, n := range l.Needs {
			if n.Item == 0 {
				continue
			}
			line(27, 221+float64(j)*25, 734, fmt.Sprintf(g.tr("%s: %d/%d  ·  Chest %d  ·  find %d  ·  keep %d for due orders", "%s: %d/%d  ·  Rương %d  ·  tìm %d  ·  dành %d cho đơn đến hạn"), g.item(n.Item), n.Bag, n.Required, n.Chest, n.Seek, n.Held), 15)
		}
		list := func(a [farm.NumItems]int) string {
			var out []string
			for item, n := range a {
				if n > 0 {
					out = append(out, fmt.Sprintf("%d %s", n, g.item(item)))
				}
			}
			if len(out) == 0 {
				return g.tr("none", "không còn")
			}
			return strings.Join(out, ", ")
		}
		line(24, 313, 736, g.tr("All deeds: ", "Tổng nguyên liệu: ")+list(l.Direct), 15)
		line(24, 344, 736, g.tr("Raw gaps after bag stock: ", "Còn thiếu đồ thô sau khi tính túi: ")+list(l.Raw), 15)
		if l.Goal != "" {
			line(24, 383, 736, g.tr("Wool Cake goal: ", "Mục tiêu bánh len: ")+g.goalName(l.Goal), 16)
		}
		line(24, 431, 738, g.tr("Arrows / tabs: target level  ·  Enter never buys a deed. Return to the counter to buy.", "Mũi tên / thẻ: chọn cấp  ·  Enter không mua đất. Quay lại quầy để mua."), 14)
	}
}
func (g *Game) goalName(k string) string {
	dst := map[string][2]string{"pouch": {"Make room in the pouch.", "Chừa thêm chỗ trong ví."}, "sell-cake": {"Sell the finished cake.", "Bán bánh len đã làm."}, "fetch-cake": {"Fetch the finished cake from the Chest.", "Lấy bánh len ở rương."}, "fetch-wheat": {"Fetch wheat from the Chest.", "Lấy lúa mì ở rương."}, "grow-wheat": {"Harvest two wheat.", "Chuẩn bị hai phần lúa mì."}, "craft-cake": {"Craft at the Workshop.", "Làm bánh ở Xưởng."}}
	if p, ok := dst[k]; ok {
		return g.tr(p[0], p[1])
	}
	kind := g.tr("sheep", "cừu")
	product := g.item(farm.Wool)
	if strings.HasSuffix(k, "-bee") {
		kind = g.tr("bees", "ong")
		product = g.item(farm.Honey)
	}
	verb := k[:strings.LastIndex(k, "-")]
	switch verb {
	case "buy":
		return fmt.Sprintf(g.tr("Buy %s.", "Mua %s."), kind)
	case "save":
		return fmt.Sprintf(g.tr("Save coins to buy %s.", "Gom xu mua %s."), kind)
	case "find-feed":
		return g.tr("Find suitable feed.", "Tìm thức ăn phù hợp.")
	case "feed":
		return fmt.Sprintf(g.tr("Feed the %s.", "Cho %s ăn."), kind)
	case "wait":
		return fmt.Sprintf(g.tr("Wait for %s.", "Chờ %s."), product)
	case "space":
		return g.tr("Free fertilizer space, then collect.", "Chừa chỗ đựng phân rồi thu.")
	case "collect":
		return fmt.Sprintf(g.tr("Collect %s.", "Thu %s."), product)
	case "fetch":
		return fmt.Sprintf(g.tr("Fetch %s from the Chest.", "Lấy %s từ rương."), product)
	case "no-room":
		return g.tr("No room for a purchase; review Animal Care.", "Hết chỗ mua thêm; xem Chăm sóc vật nuôi.")
	}
	return k
}
func (g *Game) setupInsightSmoke(scene string) error {
	c := trade.Market
	if scene == "land-plan" {
		c = trade.Land
	} else if scene != "market-outlook" {
		return fmt.Errorf("unknown counter insight %q", scene)
	}
	g.state.Day, g.state.Area = 6, farm.Town
	g.state.Player = world.Stalls[c]
	g.state.Player.Y += 52
	g.state.Inv[farm.Berry] = 9
	g.state.Inv[farm.Wheat] = 1
	g.state.Stash[farm.Wheat] = 2
	if c == trade.Market {
		g.state.Coins = trade.CoinLimit - 51
	}
	g.openTown("stall", c)
	g.insightOpen()
	if g.menu != insightPanel {
		return fmt.Errorf("counter insight unreachable")
	}
	if c == trade.Market {
		g.insight.item = farm.Berry
	} else {
		g.insight.level = 4
	}
	return nil
}
