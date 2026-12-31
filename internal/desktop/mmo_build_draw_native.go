//go:build !js

package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"slices"
)

// Render world ghost before the fixed header/footer are painted, so
// oversized house art cannot cover Sync/Logout or action controls.
func (g *mmoShell) drawMMOBuildGhost(dst *e.Image) {
	b := g.building
	if !b.open || g.preview == nil || g.townBlocksFarm() {
		return
	}
	if b.review != nil && b.review.ghost {
		o := b.review.object
		p := g.preview
		v := o.Anchor()
		if p.ghost == nil {
			p.ghost = e.NewImage(224, 240)
		}
		p.ghost.Clear()
		old := p.view
		p.view = p.ghost
		p.riverObject(o, int(v.X)-112, int(v.Y)-208, 1)
		p.view = old
		cam := g.mmoCamera()
		op := e.DrawImageOptions{Filter: e.FilterNearest}
		op.GeoM.Scale(2, 2)
		op.ColorScale.ScaleAlpha(.65)
		op.GeoM.Translate(2*(v.X-112)-float64(cam.x), 2*(v.Y-208)-float64(cam.y))
		dst.DrawImage(p.ghost, &op)
		for _, cell := range mmoBuildGhostCells(o) {
			border(dst, float64(cell.Col*32-cam.x), float64(cell.Row*32-cam.y), 32, 32, 2, maize)
		}
		if door, ok := mmoBuildGhostDoor(o); ok {
			border(dst, float64(door.Col*32-cam.x), float64(door.Row*32-cam.y), 32, 32, 2, gold)
		}
	}
}

func (g *mmoShell) drawMMOBuild(dst *e.Image) {
	b := g.building
	if !b.open || g.preview == nil || g.townBlocksFarm() {
		return
	}
	s := g.preview.s
	mmoRect(dst, mmoBuildPanel, dark)
	mmoBorder(dst, mmoBuildPanel, wood)
	g.ui.label(dst, 30, 104, "Xây & mở rộng", 22, cream)
	g.button(dst, mmoBuildClose, "B · Đóng", false)
	if b.review != nil && len(b.review.impacts) > 0 {
		g.ui.fitLabel(dst, 30, 144, 406, b.review.label, 19, maize)
		g.ui.fitLabel(dst, 30, 176, 406, fmt.Sprintf("%d chuồng bị ảnh hưởng · Trang %d/%d", len(b.review.impacts), b.reviewPage+1, mmoImpactPages(b.review)), 18, cream)
		start := b.reviewPage * mmoImpactPageSize
		end := min(len(b.review.impacts), start+mmoImpactPageSize)
		for i := start; i < end; i++ {
			impact := b.review.impacts[i]
			c := mint
			if impact.after < impact.before {
				c = maize
			}
			g.ui.fitLabel(dst, 30, float64(210+(i-start)*30), 406, impact.text(), 17, c)
		}
		if mmoImpactPages(b.review) > 1 {
			g.button(dst, mmoImpactPrev, "PgUp · Trước", false)
			g.button(dst, mmoImpactNext, "PgDn · Sau", false)
		}
		if b.reviewSeen >= mmoImpactPages(b.review)-1 {
			g.button(dst, mmoBuildConfirm, "Enter · Xác nhận", true)
		} else {
			g.ui.fitLabel(dst, 30, 540, 406, "Xem hết các chuồng trước khi xác nhận", 17, maize)
		}
		g.ui.fitLabel(dst, 30, 582, 406, "Đàn hiện tại không bị xóa · Esc hủy", 16, cream)
		return
	}
	g.button(dst, mmoBuildSpecial, "T · Cây/Ong", b.special)
	for i, k := range mmoBuildMenuKinds(b.special) {
		btn := mmoBuildKindBox(i)
		c := track
		if b.kind == k {
			c = maize
		}
		mmoRect(dst, btn, c)
		stock := s.Stock[k]
		if mmoSpecialKind(k) {
			stock = mmoSpecialStock(s, k)
		}
		g.ui.fitLabel(dst, float64(btn.x+5), float64(btn.y+4), float64(btn.w-10), fmt.Sprintf("%s [%d]", r.Catalog[k].Name, stock), 16, ink)
	}
	if mmoSpecialKind(b.kind) {
		label := fmt.Sprintf("%s · Kho %d", r.Catalog[b.kind].Name, mmoSpecialStock(s, b.kind))
		if b.kind == r.Hive {
			label += fmt.Sprintf(" · %d xu", s.HiveBuildCost())
			g.button(dst, mmoBuildBuy, "P · Mua tổ", false)
		} else {
			g.button(dst, mmoBuildBuy, "P · Tìm cô Liên", false)
		}
		g.ui.fitLabel(dst, 30, 421, 406, label, 17, mint)
	} else if !slices.Contains(mmoBuildKinds(), b.kind) {
		g.ui.fitLabel(dst, 30, 421, 406, r.Catalog[b.kind].Name+" · Công trình đã đặt", 17, mint)
	} else {
		g.ui.fitLabel(dst, 30, 421, 406, fmt.Sprintf("%s · Kho %d · %d xu / %d gỗ", r.Catalog[b.kind].Name, s.Stock[b.kind], s.BuildCost(b.kind, false), s.BuildCost(b.kind, true)), 17, mint)
		g.button(dst, mmoBuildBuy, "P · Mua", false)
		g.button(dst, mmoBuildCraft, "C · Chế tạo", false)
	}
	g.button(dst, mmoBuildPlaceBox, "G · Đặt", b.mode == mmoBuildPlace)
	g.button(dst, mmoBuildMoveBox, "M · Di chuyển", b.mode == mmoBuildMove)
	g.button(dst, mmoBuildReturnBox, "R · Thu hồi", b.mode == mmoBuildReturn)
	if b.kind.Pen() {
		g.button(dst, mmoBuildCustom, "Chuồng tự do", b.custom)
	}
	if b.review != nil {
		label := "Enter · Xác nhận"
		if b.review.reduced {
			label = "Chấp nhận giảm chỗ"
		}
		g.button(dst, mmoBuildConfirm, label, true)
		g.ui.fitLabel(dst, 30, 572, 406, b.review.label, 17, maize)
	} else {
		g.ui.fitLabel(dst, 30, 572, 406, "PgUp/PgDn chọn mẫu · Bấm vị trí ngoài bảng", 17, cream)
	}
	g.ui.fitLabel(dst, 30, 594, 406, "Server kiểm tra · Không tự ghi save", 15, mint)
}

func mmoBuildGhostCells(o r.Object) []r.Cell {
	var cells []r.Cell
	for c := range o.Cells {
		cells = append(cells, c)
	}
	return cells
}
func mmoBuildGhostDoor(o r.Object) (r.Cell, bool) {
	door := o.Door()
	return door, door.Valid() && (o.Kind.Interactive() || o.Kind == r.Hive)
}
