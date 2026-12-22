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
	switch g.s.PlanGreenhouseSeed(p.object, p.pick).Status {
	case r.FarmBatchNeedInput:
		return "Cần 1 nông sản đúng giống trong túi; không lấy hàng đang giao."
	case r.FarmBatchNoSpace:
		return "Không vừa 2 hạt trong túi; nông sản vẫn được giữ nguyên."
	case r.FarmBatchReady:
		return "Chọn Tách giống rồi xác nhận. Mẻ vật liệu cũ là thao tác riêng."
	default:
		return "Đến cửa Nhà kính và bấm E để tách giống."
	}
}

func (g *riverGame) greenhouseLegacyButton(o r.Object) (string, bool) {
	switch {
	case o.Stored > 0:
		return "Bán mẻ vật liệu cũ", true
	case o.Work > 0:
		return "Mẻ cũ đang chạy", false
	default:
		return "Mẻ cũ · 2 vật liệu", g.s.Wood >= 2
	}
}

func (g *riverGame) drawGreenhouseSeedDetails(dst *e.Image) {
	p := g.farmPanel
	o, _ := g.farmGlass()
	quote := g.s.PlanGreenhouseSeed(p.object, p.pick)
	u := g.ui
	u.fitLabel(dst, 764, 254, 346, p.pick.Name(), 27, bark)
	u.fitLabel(dst, 764, 295, 350, fmt.Sprintf("Có %d nông sản   ·   Có %d hạt", quote.Have, g.s.BagQty(r.SeedItem(p.pick))), 17, bark)
	u.fitLabel(dst, 764, 322, 349, fmt.Sprintf("1 nông sản → %d hạt cùng giống · Không phí xu", r.GreenhouseSeedOutput), 15, farmMuted)
	legacy := "Mẻ vật liệu cũ: chưa bắt đầu."
	if o.Stored > 0 {
		legacy = fmt.Sprintf("Mẻ cũ đã xong: bán được %d xu.", o.Stored*4)
	} else if o.Work > 0 {
		legacy = fmt.Sprintf("Mẻ cũ: còn %d giờ.", o.Work)
	}
	u.fitLabel(dst, 763, 466, 350, legacy, 16, farmMuted)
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
			p.message = fmt.Sprintf("Xác nhận dùng 1 × %s để nhận %d hạt cùng giống.", p.pick.Name(), quote.Give)
			return
		}
		p.confirm = false
		if !s.ExtractGreenhouseSeed(p.object, p.pick) {
			p.message = g.greenhouseSeedHint()
			return
		}
		p.message = fmt.Sprintf("Đã dùng 1 × %s; nhận %d hạt cùng giống.", p.pick.Name(), quote.Give)
		if s.PlanGreenhouseSeed(p.object, p.pick).Status != r.FarmBatchReady {
			p.focus = fCell + int(p.pick)%8
		}
	case 1:
		o, ok := g.farmGlass()
		if ok {
			p.message = s.Interact(o.Foot)
			p.focus = fCell + int(p.pick)%8
		}
	case 2:
		s.SelectedCrop = p.pick
		g.tool = r.Sow
		g.farmActivate(fClose)
		g.say("Đang cầm hạt " + s.SelectedCrop.Name())
	}
}
