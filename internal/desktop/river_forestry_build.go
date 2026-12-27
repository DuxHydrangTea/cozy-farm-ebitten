package desktop

import (
	"cozyfarm.local/golang/internal/world"
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

type riverForestryBuild struct {
	active       bool
	row          int
	moving       r.TreeView
	ticket       *r.TreeTicket
	request      r.TreeActionRequest
	frame        int
	owner        *r.State
	quote        r.TreeQuote
	previewKey   riverForestryPreviewKey
	previewValid bool
}

type riverForestryPreviewKey struct {
	request                       r.TreeActionRequest
	minute, stock, objects, coins int
	player                        world.Vec
}

// Static aiming should not clone the farm and recompute topology every
// tick. The domain always independently revalidates a deliberate commit.
func (g *riverGame) forestryPreview(req r.TreeActionRequest) r.TreeQuote {
	f := &g.forestryBuild
	key := riverForestryPreviewKey{req, g.s.Minutes, g.s.TreeStock(req.Species), len(g.s.Objects), g.s.Coins, g.s.Player}
	if !f.previewValid || f.previewKey != key {
		f.quote, _ = g.s.QuoteTreeAction(req)
		f.previewKey, f.previewValid = key, true
	}
	return f.quote
}

func (g *riverGame) clearForestryTicket() {
	if g.forestryBuild.ticket != nil {
		g.forestryBuild.ticket.Cancel()
	}
	g.forestryBuild.ticket = nil
}

// A handled save frame or mode/focus change must not leak an armed
// tree action to the ordinary construction catalog.
func (g *riverGame) interruptForestryBuild() bool {
	if !g.forestryBuild.active {
		return false
	}
	g.resetForestryBuild()
	g.mouseWorld = false
	g.pressedHUD, g.armedHUD, g.held = 0, 0, 0
	g.disarmRiverMouseAcquire()
	return true
}
func (g *riverGame) resetForestryBuild() {
	g.clearForestryTicket()
	g.forestryBuild = riverForestryBuild{}
}
func (g *riverGame) settleForestryBuild(focused bool) {
	if !focused || g.s == nil || !g.build || g.s.InTown() || g.s.InInterior() || g.help || g.inv.open || g.mapOpen || g.cropPicker || g.farmPanel.open || g.siloPanel.open || g.warehousePanel.open || g.saveExit.open || g.forestryBuild.owner != nil && g.forestryBuild.owner != g.s {
		g.interruptForestryBuild()
	}
}
func (g *riverGame) selectForestryRow(row int) {
	if row < 0 || row >= len(r.TreeCatalog()) || g.moving >= 0 {
		return
	}
	g.resetForestryBuild()
	g.forestryBuild.active = true
	g.forestryBuild.row = row
	g.forestryBuild.owner = g.s
	g.quickActive = 0
	g.penBuild = riverPenBuildUI{}
	g.armedHUD = 0
	g.notice = 0
}
func (g *riverGame) forestSpecies() r.TreeSpecies { return r.TreeCatalog()[g.forestryBuild.row] }

func (g *riverGame) treeQuoteConfirm(req r.TreeActionRequest) {
	f := &g.forestryBuild
	f.previewValid = false
	if f.ticket != nil && f.request == req {
		if f.frame == g.frame {
			return
		}
		ticket := f.ticket
		f.ticket = nil
		result, err := g.s.CommitTreeAction(ticket)
		if err != nil {
			g.say("Dữ liệu đã đổi · Xem lại xác nhận")
			return
		}
		f.moving = r.TreeView{}
		g.route = g.s.VisitorRoute()
		g.say(fmt.Sprintf("Đã thực hiện · Kho %s: %d", result.Quote.Species.Name, result.Quote.StockAfter))
		return
	}
	g.clearForestryTicket()
	quote, err := g.s.QuoteTreeAction(req)
	if err != nil {
		g.say(quote.Reason)
		return
	}
	ticket, err := g.s.BeginTreeAction(req)
	if err != nil {
		g.say("Không thể xác nhận")
		return
	}
	f.ticket, f.request, f.frame = ticket, req, g.frame
	g.say(fmt.Sprintf("%s · Kho %d > %d · Xác nhận lại cùng ô", quote.Species.Name, quote.StockBefore, quote.StockAfter))
}
func (g *riverGame) forestryConstruction(in riverInput) bool {
	f := &g.forestryBuild
	view, hit := g.s.TreeViewAt(g.aim)
	if !f.active {
		if g.moving >= 0 || !(hit && (in.move || in.remove)) {
			return false
		}
		for i, sp := range r.TreeCatalog() {
			if sp.ID == view.Species {
				g.selectForestryRow(i)
				break
			}
		}
	}
	f.owner = g.s
	if f.ticket != nil {
		req := f.request
		target := req.ToCell
		if req.Action == r.TreeReturn {
			target = req.FromCell
		}
		if (target != g.aim && (g.pointer || in.use || in.remove || in.move)) || in.dx != 0 || in.dy != 0 || g.frame-f.frame > 300 {
			g.clearForestryTicket()
		}
	}
	if in.buy || in.craft {
		g.clearForestryTicket()
		g.say("Mua cây giống tại cô Liên ở phố")
		return true
	}
	if in.move {
		g.clearForestryTicket()
		if hit {
			f.moving = view
			for i, sp := range r.TreeCatalog() {
				if sp.ID == view.Species {
					f.row = i
					break
				}
			}
			g.say("Chọn ô mới · Space/A/chuột trái xác nhận di dời")
		} else {
			g.say("Chỉ di dời cây đã trồng")
		}
		in.use = false
	}
	if in.remove {
		f.moving = r.TreeView{}
		if hit {
			g.treeQuoteConfirm(r.TreeActionRequest{Action: r.TreeReturn, Species: view.Species, TreeID: view.ID, FromCell: view.Cell})
		} else {
			g.clearForestryTicket()
			g.say("Chỉ thu hồi cây mới trồng, chưa chặt")
		}
		in.use = false
	}
	sp := g.forestSpecies()
	req := r.TreeActionRequest{Action: r.TreePlace, Species: sp.ID, ToCell: g.aim}
	if f.moving.ID != 0 {
		req.Action, req.TreeID, req.FromCell = r.TreeMove, f.moving.ID, f.moving.Cell
		req.Species = f.moving.Species
	}
	if in.use {
		g.treeQuoteConfirm(req)
	}
	// Read-only preview with existing stage art and root; never create a ticket from Draw.
	q := g.forestryPreview(req)
	g.problem = q.Reason
	if q.Ready {
		g.problem = ""
	}
	day := g.s.NextDawnDay() - 1
	meta := &r.PlantedTreeMeta{MidDawn: day + (sp.GrowDays+1)/2, MatureDawn: day + sp.GrowDays}
	if f.moving.ID != 0 {
		meta.MidDawn, meta.MatureDawn = f.moving.MidDawn, f.moving.MatureDawn
	}
	g.preview = r.Object{Kind: sp.Kind, TypeID: sp.ID, Foot: g.aim, PlantedTree: meta}
	return true
}
func (g *riverGame) forestTreeDetails(v r.TreeView) string {
	stage := "Mới trồng"
	if v.Stage == r.TreeMid {
		stage = "Đang lớn"
	}
	if v.Stage == r.TreeMature {
		stage = "Trưởng thành"
	}
	if g.riverRealClockActive() {
		if v.Stage != r.TreeMature {
			return fmt.Sprintf("%s · Còn %s · giờ thực", stage, realtimeDuration(v.MatureMinute-g.s.Minutes))
		}
		return fmt.Sprintf("%s · %d nhát · %d gỗ", stage, v.HitsRemaining, v.WoodYield)
	}
	plantDay := -1
	if v.PlantedMinute >= 360 {
		plantDay = (v.PlantedMinute - 360) / r.Day
	}
	return fmt.Sprintf("%s · Tuổi %d ngày · Hư %d · %d nhát · %d gỗ", stage, max(0, g.s.NextDawnDay()-1-plantDay), v.Damage, v.HitsRemaining, v.WoodYield)
}
func (g *riverGame) drawForestryCatalog(dst *e.Image) {
	f := &g.forestryBuild
	ui := g.ui
	ui.label(dst, 40, 125, "KHO / CÂY GỖ", 19, maize)
	for i, sp := range r.TreeCatalog() {
		y := float64(160 + i*55)
		if i == f.row || g.hoverHUD() == rhRow+i {
			fill(dst, 33, y, 243, 50, trackDark)
		}
		if v, ok := riverTreeStageVisual(sp.ID, 0); ok {
			if im := g.art[v.key]; im != nil {
				var op e.DrawImageOptions
				op.Filter = e.FilterNearest
				op.GeoM.Scale(2, 2)
				op.GeoM.Translate(44, y+3)
				dst.DrawImage(im, &op)
			}
		}
		ui.fitLabel(dst, 88, y+4, 143, sp.Name, 17, cream)
		ui.label(dst, 237, y+4, fmt.Sprint(g.s.TreeStock(sp.ID)), 15, cream)
		details := fmt.Sprintf("%d ngày · %d gỗ", sp.GrowDays, sp.WoodYield)
		if g.riverRealClockActive() {
			details = fmt.Sprintf("%s · %d gỗ", realtimeDuration(g.s.TreeGrowMinutes(sp.ID)), sp.WoodYield)
		}
		ui.fitLabel(dst, 88, y+26, 177, details, 14, maize)
	}
	sp := g.forestSpecies()
	if v, ok := riverTreeStageVisual(sp.ID, 2); ok {
		if im := g.art[v.key]; im != nil {
			var op e.DrawImageOptions
			op.Filter = e.FilterNearest
			op.GeoM.Scale(2, 2)
			op.GeoM.Translate(44, 331)
			dst.DrawImage(im, &op)
		}
	}
	ui.fitLabel(dst, 135, 339, 140, "Khi trưởng thành", 15, maize)
	ui.fitLabel(dst, 135, 364, 140, fmt.Sprintf("%d gỗ", sp.WoodYield), 15, cream)
	ui.fitLabel(dst, 135, 387, 140, "Gốc cố định", 15, cream)
	ui.fitLabel(dst, 40, 478, 233, "Mua giống tại cô Liên", 15, maize)
	ui.fitLabel(dst, 40, 503, 233, g.riverHint("Cuộn chọn loài", "LB/RB chọn loài"), 15, cream)
}
func (g *riverGame) drawForestryRoot(dst *e.Image, ox, oy int) {
	if !g.forestryBuild.active || !g.preview.Foot.Valid() {
		return
	}
	q := g.preview.TreeGround().Root
	a := g.preview.Anchor()
	c := mint
	if g.problem != "" {
		c = clay
	}
	border(dst, 2*(a.X+float64(q.Min.X))-float64(ox), 2*(a.Y+float64(q.Min.Y))-float64(oy), float64(q.Dx()*2), float64(q.Dy()*2), 2, c)
}
func (g *riverGame) forestryDockText() string {
	f := &g.forestryBuild
	if f.ticket != nil {
		q := f.ticket.Quote()
		return fmt.Sprintf("Xác nhận %s · Kho %d > %d · Lặp lại thao tác cùng ô", q.Species.Name, q.StockBefore, q.StockAfter)
	}
	if f.moving.ID != 0 {
		return "Di dời cây · Chọn ô mới · 2 lần đặt để xác nhận"
	}
	if g.problem != "" {
		return g.problem
	}
	return "Trồng cây · 2 lần đặt để xác nhận"
}
