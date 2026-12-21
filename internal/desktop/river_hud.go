package desktop

import (
	"fmt"
	"slices"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func (g *riverGame) riverHUD(dst *e.Image, ox, oy int) {
	ui, s := g.ui, g.s
	bg := rgb{24, 43, 45, 245}
	panel := func(x, y, w, h float64) { fill(dst, x, y, w, h, bg); fill(dst, x, y, 4, h, maize) }
	tile := func(p r.Cell, c rgb) {
		x, y := float64(2*(p.Col*16-ox)), float64(2*(p.Row*16-oy))
		fill(dst, x, y, 32, 32, rgb{c.R / 4, c.G / 4, c.B / 4, 64})
		border(dst, x, y, 32, 32, 2, c)
	}
	if g.build {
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
			op.GeoM.Translate(2*(v.X-float64(ox)-112), 2*(v.Y-float64(oy)-208))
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
		}
	} else {
		for _, q := range s.Targets(g.tool, g.aim, g.dir, g.charge()) {
			c := [4]rgb{{244, 106, 93, 255}, {153, 255, 173, 255}, {255, 183, 64, 255}, {108, 207, 247, 255}}[q.Status]
			tile(q.Cell, c)
		}
	}
	panel(22, 20, 306, 70)
	ui.label(dst, 40, 27, fmt.Sprintf("NGÀY  %02d      %02d:%02d", s.Minutes/r.Day+1, s.Minutes%r.Day/60, s.Minutes%60), 23, cream)
	ui.label(dst, 40, 59, fmt.Sprintf("%s    /    %d xu    /    %d vật liệu", r.Weather[s.Phase], s.Coins, s.Wood), 16, maize)
	panel(972, 20, 285, 70)
	ui.label(dst, 991, 28, fmt.Sprintf("Bình  %d / %d      •      Cấp %d", s.Can, s.Capacity(), s.Level+1), 19, cream)
	fill(dst, 991, 63, 246, 7, deep)
	fill(dst, 991, 63, 246*float64(s.Can)/float64(s.Capacity()), 7, mint)
	if g.build {
		panel(22, 112, 267, 419)
		category := "TRANG TRÍ"
		if g.kind.Interactive() {
			category = "CÔNG TRÌNH"
		} else if g.kind <= r.Path {
			category = "LỐI & RÀO"
		}
		ui.label(dst, 40, 125, "KHO   /   "+category, 19, maize)
		start := max(0, min(len(r.Buildable)-12, slices.Index(r.Buildable, g.kind)-6))
		for row, k := range r.Buildable[start : start+12] {
			y := float64(160 + row*26)
			if k == g.kind {
				fill(dst, 33, y-2, 243, 27, trackDark)
			}
			ui.label(dst, 44, y, r.Catalog[k].Name, 17, cream)
			ui.label(dst, 238, y, fmt.Sprint(s.Stock[k]), 16, cream)
		}
		cost := r.Catalog[g.kind].Cost
		ui.label(dst, 40, 476, fmt.Sprintf("P  Mua %d xu   •   C  Tạo %d", cost, (cost+1)/2), 16, maize)
		ui.label(dst, 40, 500, "Z / X   hoặc cuộn để chọn", 15, cream)
		panel(180, 631, 920, 66)
		status := g.problem
		if status == "" {
			status = "Có thể đặt"
		}
		ui.fitLabel(dst, 205, 636, 865, r.Catalog[g.preview.Kind].Name+"    /    "+status, 20, maize)
		ui.label(dst, 205, 665, "Space   Đặt       M   Di dời       R   Thu hồi       B   Đóng kho       Esc   Hủy       F1   Trợ giúp", 17, cream)
	} else {
		panel(253, 628, 774, 72)
		for i, name := range r.Tools {
			x := float64(272 + i*115)
			if i == int(g.tool) {
				fill(dst, x-4, 636, 109, 29, trackDark)
			}
			ui.label(dst, x+2, 637, fmt.Sprintf("%d   %s", i+1, name), 18, cream)
		}
		ui.label(dst, 857, 637, "B   Xây dựng", 18, maize)
		saveText := "F5   Lưu"
		if g.path == "" {
			saveText = "Xem thử • Không lưu"
		}
		ui.fitLabel(dst, 277, 670, 727, "Space   Dùng     E   Tương tác     U   Nâng bình (25 xu)     "+saveText+"     F1   Trợ giúp", 16, cream)
	}
	msg := ""
	if f, ok := s.Fields[g.aim.ID()]; ok && g.aim.Valid() {
		msg = fmt.Sprintf("Độ ẩm %.0f%%     •     Sinh trưởng %.0f%%", f.Moist, f.Growth*100)
	}
	if i := s.Index(g.aim); i >= 0 {
		o := s.Objects[i]
		msg = r.Catalog[o.Kind].Name
		if o.Kind.Pen() {
			msg += fmt.Sprintf("    •    %d/4 con", len(o.Herd))
		}
		if o.Kind == r.Shed {
			msg += fmt.Sprintf("    •    %d vật liệu", o.Stored)
		}
	}
	if !g.build {
		if i := s.Nearby(g.aim); i >= 0 {
			o := s.Objects[i]
			action := [9]string{"Ngủ đến 06:00", "Cất / lấy vật liệu", "Châm nước", "Thêm bò / bán sữa", "Thêm gà / bán trứng", "Sản xuất / bán", "Sản xuất / bán", "Sản xuất / bán", "Bán vật liệu"}
			msg = "E    " + r.Catalog[o.Kind].Name + "    •    " + action[o.Kind]
			if o.Kind == r.Shed {
				msg += fmt.Sprintf("    (%d)", o.Stored)
			}
		}
	}
	if g.notice > 0 {
		msg = g.msg
	}
	if msg != "" {
		panel(342, 21, 598, 42)
		ui.fitLabel(dst, 359, 29, 565, msg, 17, cream)
	}
	if g.help {
		panel(208, 82, 864, 546)
		ui.label(dst, 246, 106, "Nông trại bên suối", 32, maize)
		lines := []string{
			"WASD / phím mũi tên   Đi     •     Shift   Chạy     •     1–5   Chọn công cụ",
			"Space hoặc chuột trái để dùng. Giữ để mở rộng vùng tưới, thả để tưới.",
			"Esc / chuột phải   Hủy      •      Ô cam thiếu nước, xanh lam đã đủ nước.",
			"Dọn cây, đá bằng 5. Cuốc đất, gieo lúa, tưới mỗi ngày. Gặt sau 3 ngày đủ ẩm.",
			"Gặt tự bán lúa. Sau 3 ô, nhận một đèn và mở khóa mẫu vĩnh viễn.",
			"E gần cửa nhà để ngủ, tại giếng / bờ nước để châm bình, tại kho để cất / lấy.",
			"B   Kho xây dựng. P mua, C chế tạo. Dùng chuột để căn trang trí theo bước 4 px.",
			"M tại vật thể rồi đi đến nơi mới. Đặt bằng Space / chuột trái. R cất trang trí.",
			"E ở chuồng để mua con (10 xu) hoặc bán sản phẩm. Quầy hàng bán vật liệu.",
			"E ở cối xay / xưởng / nhà kính để dùng 2 vật liệu, quay lại sau 6 giờ để bán thành phẩm.",
			"Tay cầm: cần trái đi, A dùng, B hủy, X tương tác, Y xây, LB/RB chọn, View nâng bình.",
			"D-pad: ↑ di dời    ↓ thu hồi    ← chế tạo    → mua. Tự lưu mỗi phút và khi đóng.",
		}
		if g.path == "" {
			lines[len(lines)-1] = "D-pad: ↑ di dời    ↓ thu hồi    ← chế tạo    → mua. Bản xem thử không lưu."
		}
		for i, line := range lines {
			ui.fitLabel(dst, 246, 163+float64(i*33), 790, line, 17, cream)
		}
		ui.label(dst, 246, 581, "F1   Trở về      •      Thời gian vẫn trôi khi mở bảng này", 17, maize)
	}
}
