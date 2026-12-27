package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func (g *riverGame) farmGlass() (r.Object, bool) {
	i := g.farmPanel.object
	if i >= 0 && i < len(g.s.Objects) && g.s.Objects[i].Kind == r.Glass {
		return g.s.Objects[i], true
	}
	return r.Object{}, false
}

func (g *riverGame) inGreenhouseSeedPanel() bool {
	_, glass := g.farmGlass()
	return glass && g.farmPanel.mode == farmShop
}

func (g *riverGame) greenhouseSeedHint() string {
	p := g.farmPanel
	q := g.s.PlanGreenhouseSeed(p.object, p.pick)
	switch q.Status {
	case r.FarmBatchNeedInput:
		return fmt.Sprintf("Cần %d nông sản đúng giống trong túi; không lấy hàng đang giao.", q.Need)
	case r.FarmBatchNoSpace:
		return "Không vừa 2 hạt trong túi; nông sản vẫn được giữ nguyên."
	case r.FarmBatchReady:
		return "Chọn Tách giống rồi xác nhận. Mẻ vật liệu cũ là thao tác riêng."
	default:
		return "Đến cửa Nhà kính và bấm E để tách giống."
	}
}

func (g *riverGame) drawGreenhouseSeedDetails(dst *e.Image) {
	p := g.farmPanel
	quote := g.s.PlanGreenhouseSeed(p.object, p.pick)
	u := g.ui
	u.fitLabel(dst, 764, 254, 346, p.pick.Name(), 27, bark)
	u.fitLabel(dst, 764, 295, 350, fmt.Sprintf("Có %d nông sản   ·   Có %d hạt", quote.Have, g.s.BagQty(r.SeedItem(p.pick))), 17, bark)
	u.fitLabel(dst, 764, 322, 349, fmt.Sprintf("%d nông sản cho %d hạt cùng giống · 0 xu", quote.Need, quote.Give), 15, farmMuted)
	g.drawLegacyBatchStatus(dst, 466)
}

func (g *riverGame) greenhouseSeedAction(i int) {
	p := &g.farmPanel
	s := g.s
	switch i {
	case 0:
		quote := s.PlanGreenhouseSeed(p.object, p.pick)
		if quote.Status != r.FarmBatchReady {
			p.confirm = false
			p.message = g.greenhouseSeedHint()
			return
		}
		if !p.confirm || p.greenhouseCrop != p.pick {
			p.confirm, p.greenhouseCrop = true, p.pick
			p.message = fmt.Sprintf("Xác nhận dùng %d × %s để nhận %d hạt cùng giống.", quote.Need, p.pick.Name(), quote.Give)
			return
		}
		p.confirm = false
		if !s.ExtractGreenhouseSeed(p.object, p.pick) {
			p.message = g.greenhouseSeedHint()
			return
		}
		p.message = fmt.Sprintf("Đã dùng %d × %s; nhận %d hạt cùng giống.", quote.Need, p.pick.Name(), quote.Give)
		if s.PlanGreenhouseSeed(p.object, p.pick).Status != r.FarmBatchReady {
			p.focus = fCell + int(p.pick)%8
		}
	case 2:
		if !g.equipSeedItem(p.pick, 0) {
			return
		}
		g.farmActivate(fClose)
		g.say("Đang cầm hạt " + s.SelectedCrop.Name())
	}
}
