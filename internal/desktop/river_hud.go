package desktop

import (
	rivercontent "cozyfarm.local/golang/content/river"
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	riverWorldNoticeY   = 21
	riverWorldNoticeH   = 42
	riverTileInfoY      = 74
	riverNoticeGap      = 8
	riverStackedNoticeY = riverSaveToastY + riverSaveToastH + riverNoticeGap
)

// Both pointer routing and Draw use these authored, logical dimensions.
func riverWorldNoticeBounds(y float64) box {
	return box{342, int(y), 598, riverWorldNoticeH}
}

func (g *riverGame) hitRiverVisibleTopNotices(x, y int) bool {
	if !g.riverSaveToastVisible() {
		return false
	}
	if riverSaveToastBounds().contains(x, y) {
		return true
	}
	// Resolve the notice text only for a mouse potentially inside the
	// moved strip. Do not turn passive F6 overlays or empty space into HUD.
	if !riverWorldNoticeBounds(riverStackedNoticeY).contains(x, y) {
		return false
	}
	n := g.layoutRiverTopNotice(g.riverHUDText(g.riverHUDAimedVisitor()))
	return n.text != "" && n.worldY == riverStackedNoticeY
}

type riverTopNoticeLayout struct {
	text          string
	worldY, gridY float64
}

func (g *riverGame) riverHUDAimedVisitor() bool {
	return !g.build && !g.help && !g.mapOpen && !g.inv.open && !g.cropPicker && !g.farmPanel.open && g.aimedRiverVisitor()
}

func (g *riverGame) layoutRiverTopNotice(msg string) riverTopNoticeLayout {
	out := riverTopNoticeLayout{text: msg, worldY: riverWorldNoticeY, gridY: riverTileInfoY}
	if msg == "" || !g.riverSaveToastVisible() {
		return out
	}
	// Save keeps its original reserved spot, including during paused screens.
	// The underlying world strip isn't part of a modal and must not cross its header.
	if g.help || g.mapOpen || g.inv.open || g.cropPicker || g.farmPanel.open {
		out.text = ""
		return out
	}
	out.worldY = riverStackedNoticeY
	out.gridY += out.worldY - riverWorldNoticeY
	return out
}

// The equipped rod owns Space/A/world-click, so the old hoe/watering/clear
// target must not be painted over the rod or bobber. Contextual E/X prompts
// and the higher-priority construction/visitor overlays remain separate.
func (g *riverGame) riverToolReticleTargets() []r.Target {
	if g.fishing.selected || g.tool == riverBareHand {
		return nil
	}
	return g.toolTargets(g.charge())
}

func (g *riverGame) riverHUD(dst *e.Image, ox, oy int, visitor bool, top riverTopNoticeLayout, reservedGrid box) {
	ui, s := g.ui, g.s
	bg := rgb{24, 43, 45, 245}
	panel := func(x, y, w, h float64) { fill(dst, x, y, w, h, bg); fill(dst, x, y, 4, h, maize) }
	tile := func(p r.Cell, c rgb) (float64, float64) {
		x, y := float64(p.Col*32-ox), float64(p.Row*32-oy)
		fill(dst, x, y, 32, 32, rgb{c.R / 4, c.G / 4, c.B / 4, 64})
		border(dst, x, y, 32, 32, 2, c)
		return x, y
	}
	g.drawPenBuildOverlay(dst, ox, oy)
	g.drawSiloBuildCoverage(dst, ox, oy)
	if g.riverBuildingReturnPending() {
		tile(g.buildingReturn.aim, gold)
	} else if g.build {
		o := g.preview
		if o.Foot.Valid() {
			v := o.Anchor()
			var op e.DrawImageOptions
			op.Filter = e.FilterNearest
			op.GeoM.Scale(2, 2)
			op.ColorScale.ScaleAlpha(.6)
			// Render the preview at native resolution in a bounded reusable image.
			if g.ghost == nil {
				g.ghost = e.NewImage(224, 240)
			}
			g.ghost.Clear()
			old := g.view
			g.view = g.ghost
			g.riverObject(o, int(v.X)-112, int(v.Y)-208, 1)
			g.view = old
			op.GeoM.Translate(2*(v.X-112)-float64(ox), 2*(v.Y-208)-float64(oy))
			dst.DrawImage(g.ghost, &op)
			c := mint
			if g.problem != "" {
				c = clay
			}
			for p := range o.Cells {
				tile(p, c)
			}
			if o.Kind.Interactive() {
				tile(o.Door(), gold)
			}
			if g.problem == r.PreparedPlotClearance {
				s.PreparedPlotsAtRisk(o, func(p r.Cell) bool {
					drawRiverBlockedPlot(dst, float64(p.Col*32-ox), float64(p.Row*32-oy))
					return true
				})
			}
		}
	} else if visitor {
		tile(g.aim, mint)
	} else {
		for _, q := range g.riverToolReticleTargets() {
			// The updated plot is already "invalid" to hoe or "full" of water.
			// Do not paint that next-action glyph over a successful strike.
			if !g.mouseWorld && q.Status == r.Invalid && g.s.NearTravel() {
				continue
			}
			if g.contactOwnsTarget(q.Cell) {
				continue
			}
			cue := riverCueFor(q.Status)
			x, y := tile(q.Cell, cue.tint)
			drawRiverTargetMark(dst, x, y, cue)
		}
	}
	g.drawForestryRoot(dst, ox, oy)
	g.drawFarmFieldHUD(dst, ox, oy, reservedGrid)
	g.riverStatus(dst)
	if g.build {
		panel(22, 112, 267, 419)
		if g.forestryBuild.active {
			g.drawForestryCatalog(dst)
		} else {
			category := "TRANG TRÍ"
			if g.kind.Interactive() {
				category = "CÔNG TRÌNH"
			} else if g.kind <= r.Gate {
				category = "CỔNG & RÀO"
			}
			ui.label(dst, 40, 125, "KHO   /   "+category, 19, maize)
			start := g.catalogStart()
			for row, k := range r.Buildable[start : start+12] {
				y := float64(160 + row*26)
				if k == g.kind || g.hoverHUD() == rhRow+row {
					fill(dst, 33, y-2, 243, 27, trackDark)
				}
				ui.label(dst, 44, y, r.Catalog[k].Name, 17, cream)
				ui.label(dst, 238, y, hiveStockText(s, k), 16, cream)
			}
			cost := r.Catalog[g.kind].Cost
			price := warehouseBuildPriceLine(g.kind, s)
			if g.kind == r.Hive {
				price = fmt.Sprintf("Mua %d xu · Không chế tạo", s.CoinScale(96))
			}
			if price == "" {
				price = fmt.Sprintf("Mua %d xu  •  Tạo %d vật liệu", s.CoinScale(cost), (cost+1)/2)
			}
			ui.fitLabel(dst, 40, 478, 233, price, 15, maize)
			ui.label(dst, 40, 503, g.riverHint("Cuộn để xem thêm", "LB/RB đổi mẫu"), 15, cream)
		}
	}
	if !g.help {
		g.riverDock(dst)
		g.drawRiverGuide(dst)
	}
	if top.text != "" {
		b := riverWorldNoticeBounds(top.worldY)
		panel(float64(b.x), float64(b.y), float64(b.w), float64(b.h))
		ui.fitLabel(dst, 359, top.worldY+8, 565, top.text, 17, cream)
	}
	if g.help {
		mocLaDraw(dst, "panel_paper", box{208, 82, 864, 546})
		ui.label(dst, 246, 106, "Nông trại bên suối", 32, mocLaInk)
		paused := g.riverClockModalText()
		if g.path != "" {
			paused += g.riverHint(" · F5 lưu", " · Lưu trong Túi")
		} else {
			paused += " · Không lưu"
		}
		ui.fitLabel(dst, 770, 113, 265, paused, 17, mocLaInk)
		g.drawCurrentRiverMotion(dst, riverMotionFarmHelp)
		g.drawRiverMotionStatus(dst, 770, 138, 265, mocLaMuted)

		for i, line := range g.riverHelpLines(riverFarmHelpKeyboard) {
			ui.fitLabel(dst, 246, 163+float64(i*31), 790, line, 17, mocLaInk)
		}
		ui.label(dst, 246, 581, g.riverHint("F3 bật hoặc ẩn chỉ dẫn làm quen", "RT bật hoặc ẩn chỉ dẫn làm quen"), 17, mocLaInk)
		g.drawMocLaHelpControl(dst, riverGuideHelp)
		g.drawMocLaHelpControl(dst, g.riverHelpBack())
	}
}

var riverFarmHelpKeyboard = []string{
	"WASD / phím mũi tên   Đi     •     Shift   Chạy     •     1–5   Chọn công cụ",
	"Space hoặc chuột trái để dùng. Giữ để mở rộng vùng tưới, thả để tưới.",
	"Esc / B: hủy, tay không mở menu. Chuột phải: hủy. F6: lưới ô, F8: va chạm.",
	"Ô ngắm: + dùng được, × không hợp lệ, ! bình thiếu nước, = đất đủ ẩm, khung rỗng: túi đầy.",
	"Cuốc một lần trên cỏ trống, chọn 2 để gieo. G chọn giống (tay cầm: nhấn cần phải).",
	"Tưới để cây lớn nhanh. Gặt vào túi, chọn Nông vụ (F2) để giao hoặc chế biến.",
	"I mở túi. F2 / nhấn cần trái mở sổ nông vụ. E ở nhà để ngủ hoặc cạnh giếng để châm nước.",
	"B kho xây dựng · J cây gỗ / cuộn chọn mẫu · P mua, C chế tạo.",
	"M tại vật thể rồi đi đến nơi mới. Đặt bằng Space / chuột trái. R cất trang trí.",
	"E ở cửa chuồng: nạp máng, thu hàng, mua thêm. Đồng hồ 06:00 chốt chi trả và sản xuất.",
	"Phố: F4 tìm ao gần chú Đức để nhận cần (F / Túi). Mua giống và bán nông sản tại chợ.",
	"Tay cầm: cần trái đi, A dùng, B hủy/menu, X tương tác, Y xây, LB/RB chọn, View nâng bình.",
	"D-pad ngoài xây: trái/lên/phải chọn ô 6–8. Khi xây: lên di dời, xuống thu hồi, trái chế, phải mua.",
}

func (g *riverGame) riverHUDText(visitor bool) string {
	if !g.build && !g.help && !g.mapOpen && !g.inv.open && !g.farmPanel.open && !g.cropPicker && g.s.NearTravel() {
		return g.riverHint("E", "X") + "   Đi đến " + rivercontent.Active().Town.Name
	}

	s := g.s
	msg := ""
	if f, ok := s.Fields[g.aim.ID()]; ok && g.aim.Valid() {
		msg = fmt.Sprintf("Luống trống   •   Độ ẩm %.0f%%", f.Moist)
		if f.Planted {
			msg = ""
		}
		if f.Bare {
			msg = "Đất trống • Cuốc để chuẩn bị gieo"
		}
	}
	if i := s.Index(g.aim); i >= 0 {
		o := s.Objects[i]
		msg = o.DisplayName()
		if v, ok := s.TreeViewAt(g.aim); ok {
			msg += " · " + g.forestTreeDetails(v)
		}
		if !g.build && g.tool == r.Clear && o.IsTree() {
			msg += fmt.Sprintf("   •   Rìu: còn %d nhát", s.TreeStrikesRemaining(o))
		}
		if o.Kind.Pen() {
			if v, ok := s.PenStatusAt(i); ok {
				msg += "    •    " + penHudLabel(v, g.penVI())
			}
		}
		if o.Kind == r.Shed {
			v := s.WarehouseView(i)
			msg = fmt.Sprintf("Kho Cấp %d · Kho chung %d/%d ô · %d gỗ tại kho", v.Level, v.Used, v.Capacity, v.StoredWood)
		}
	}
	if !g.build {
		if i := s.Nearby(g.aim); i >= 0 {
			o := s.Objects[i]
			action := [9]string{"Ngủ đến 06:00", "Mở kho", "Châm nước", "Mở bảng chuồng bò", "Mở bảng chuồng gà", "Mở Nhà kính", "Chế biến", "Chế biến", "Mở thùng giao hàng"}
			if g.riverRealClockActive() {
				action[0] = "Nghỉ · không tua giờ"
			}
			if o.Kind == r.Hive {
				msg = g.riverHint("E", "X") + " · Mở tổ ong"
			} else if o.Kind == r.Silo {
				msg = g.riverHint("E", "X") + "    •    Mở silo cám"
			} else if o.Kind >= 0 && int(o.Kind) < len(action) {
				msg = g.riverHint("E", "X") + "    " + r.Catalog[o.Kind].Name + "    •    " + action[o.Kind]
			}
			if o.Kind == r.House && s.NearInteriorEntrance() && g.interiorArtReady {
				msg = g.riverHint("E vào nhà · Nhấp Tương tác để ngủ", "X vào nhà · Đứng cạnh cửa và hướng vào để ngủ")
				if g.riverRealClockActive() {
					msg = g.riverHint("E vào nhà · Nhấp Tương tác để nghỉ, không tua giờ", "X vào nhà · Hướng vào cửa để nghỉ, không tua giờ")
				}
			} else if o.Kind == r.House && !riverSleepAim(o, g.aim) {
				msg = g.riverSleepPrompt()
			}
			if o.Kind == r.Shed {
				v := s.WarehouseView(i)
				if v.Near {
					msg = fmt.Sprintf("%s · Mở kho Cấp %d · Kho chung %d/%d ô", g.riverHint("E", "X"), v.Level, v.Used, v.Capacity)
				} else {
					msg = "Đến gần đúng cửa kho"
				}
			}
		}
	}
	if !g.build {
		if i, near := g.farmBinAt(g.aim); i >= 0 {
			msg = "Giỏ giao hàng · Đến gần để mở"
			if near {
				msg = g.riverHint("Giỏ giao hàng  •  Nhấp hoặc E để mở. Thanh toán 06:00.", "Giỏ giao hàng  •  X mở. Thanh toán 06:00.")
			}
		}
	}
	if visitor {
		msg = g.riverHint("E", "X") + "    ·    Hỏi khách ghé thăm"
	}
	if !g.build && !g.help && s.CanRefillAt(g.aim) {
		msg = g.riverHint("E", "X") + "    ·    Châm nước"
	}
	if !g.build {
		if node, ok := s.SurfaceResourceAt(g.aim); ok {
			msg = fmt.Sprintf("Mỏ %s   •   Còn %d nhát", node.Item.Name(), node.Remaining)
			if g.tool != r.Clear {
				msg += "   •   Chọn Dọn (5)"
			} else {
				msg += g.riverHint("   •   Nhấp / Space để đập", "   •   A để đập")
			}
		}
	}
	if summary := g.siloPreviewSummary(); summary != "" {
		msg = summary
	}
	if prompt := g.riverBuildingReturnPrompt(); prompt != "" {
		msg = prompt
	} else if g.notice > 0 {
		msg = g.riverDisplayedNotice()
	}
	return msg
}
