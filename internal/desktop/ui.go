package desktop

import (
	"fmt"

	"github.com/hajimehoshi/ebiten/v2"

	"cozyfarm.local/golang/internal/bedtime"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
	"cozyfarm.local/golang/pkg/cozykit/collision"
	"cozyfarm.local/golang/pkg/cozykit/ui"
)

type box struct{ x, y, w, h int }

func (b box) rect() collision.Rect   { return collision.Rect{X: b.x, Y: b.y, W: b.w, H: b.h} }
func (b box) contains(x, y int) bool { return b.rect().Contains(x, y) }
func slotRow(w, h int) ui.Row        { return ui.CenteredRow(w, h-60, 9, 51, 47, 5) }
func slots(w, h int) (slots [9]box) {
	row := slotRow(w, h)
	for i := range slots {
		cell := row.Cell(i)
		slots[i] = box{cell.X, cell.Y, cell.W, cell.H}
	}
	return
}
func hitSlot(w, h, x, y int) int    { return slotRow(w, h).Hit(x, y) }
func modalButtons(w int) (box, box) { return box{w/2 - 160, 360, 150, 40}, box{w/2 + 10, 360, 150, 40} }
func (g *Game) item(i int) string {
	if !g.vi {
		return farm.ItemName(i)
	}
	items := [...]string{"Tay trống", "Hạt lúa mì", "Hạt quả mọng", "Hạt dưa", "Hạt bí ngô", "Lúa mì", "Quả mọng", "Dưa", "Bí ngô", "Trứng", "Sữa", "Len", "Trứng vịt", "Mật ong", "Phân bón", "Bánh mì", "Phô mai", "Bánh len", "Hạt củ cải tuyết", "Hạt hướng dương", "Hạt mận trăng", "Củ cải tuyết", "Hướng dương", "Mận trăng", "Bánh quả mọng", "Bánh hướng dương", "Mứt mận"}
	if i < 0 || i >= len(items) {
		return "?"
	}
	return items[i]
}
func (g *Game) actionPrompt() string {
	if g.menu == focusPanel {
		return g.tr("Focus: use the selected target, or close to return.", "Chọn mục tiêu: dùng đúng mục đã chọn hoặc đóng để quay lại.")
	}
	if h := g.plazaActionHint(); h != "" {
		return h
	}
	t := g.nearTarget()
	key := "E"
	if g.activePad {
		key = "A"
	}
	if t.Kind != "bed" && world.ChestNear(world.Area(g.state.Area), g.state.Player) {
		if g.activePad {
			return g.tr("LB + B   Farmhouse chest", "LB + B   Rương cạnh nhà")
		}
		return g.tr("B   Open farmhouse chest", "B   Mở rương cạnh nhà")
	}
	switch t.Kind {
	case "bed":
		if g.state.Clock >= farm.Dusk {
			if g.state.Day >= farm.LastDay {
				return key + g.tr("   Review final day", "   Xem lại ngày cuối")
			}
			if bedtime.Forecast(&g.state).Required {
				return key + g.tr("   Review before resting", "   Xem việc còn chờ trước khi ngủ")
			}
			return key + g.tr("   Rest for the night", "   Nghỉ qua đêm")
		}
		return g.tr("Farmhouse  ·  Sleep here after dusk", "Nhà nông  ·  Trở lại sau hoàng hôn để ngủ")
	case "plot":
		if t.Index >= 0 && t.Index < len(g.state.Plots) {
			p := g.state.Plots[t.Index]
			if p.Crop != 0 {
				if p.Growth >= 1 {
					return key + g.tr("   Harvest ripe crop", "   Thu hoạch cây chín")
				}
				return fmt.Sprintf("%s  ·  %.0f%%", g.tr("Growing", "Đang lớn"), p.Growth*100)
			}
		}
		if g.state.SelectedItem() == 0 {
			return g.tr("Select seeds (2), then press E at the plot", "Chọn hạt giống (2), rồi nhấn E tại ô đất")
		}
		return key + g.tr("   Tend this plot", "   Chăm ô đất này")
	case "gate":
		if g.state.Area == 0 {
			return key + g.tr("   Visit Shop Town", "   Sang phố chợ")
		}
		return key + g.tr("   Return to the farm", "   Trở về nông trại")
	case "pen":
		if g.activePad {
			return g.tr("A: tend enclosure   •   RB+Y: animal care", "A: chăm chuồng   •   RB+Y: vật nuôi")
		}
		return key + g.tr("   Tend enclosure   •   Y: animal care", "   Chăm chuồng   •   Y: xem vật nuôi")
	case "processor":
		return key + g.tr("   Open the workshop", "   Mở xưởng chế biến")
	case "stall":
		return key + "   " + g.counterTitle(t.Index)
	case "npc":
		return key + g.tr("   Talk to ", "   Trò chuyện với ") + town.Name(t.Index)
	}
	if g.state.Area == 0 && g.state.Day == 1 && g.state.Inv[1] > 0 {
		return g.tr("Go to the field and select wheat seeds.", "Đến ruộng và chọn hạt lúa mì.")
	}
	if g.state.Area != 0 {
		return g.tr("Follow the main road west to return to the farm.", "Đi theo đường chính về phía tây để trở lại nông trại.")
	}
	return g.tr("Walk to a plot, enclosure or gate to interact.", "Đến gần ô đất, chuồng hoặc cổng để tương tác.")
}
func (g *Game) hud(s *ebiten.Image) {
	w, h := float64(g.w), float64(g.h)
	fill(s, 12, 14, 229, 47, rgb{44, 56, 43, 190})
	fill(s, 10, 10, 229, 47, deep)
	fill(s, 13, 13, 3, 41, gold)
	g.label(s, 24, 13, "COZY  HOLLOW  FARM", 16, cream)
	area := g.tr("FARM", "NÔNG TRẠI")
	if g.state.Area != 0 {
		area = g.tr("SHOP TOWN", "PHỐ CHỢ")
	}
	mode := g.tr("GO PROFILE", "HỒ SƠ GO")
	if g.opt.Demo {
		mode = g.tr("DEMO  /  NO SAVE", "DEMO  /  KHÔNG LƯU")
	}
	g.label(s, 24, 36, area+"   ·   "+mode, 11, mint)
	seasons := [4]string{g.tr("Spring", "Xuân"), g.tr("Summer", "Hạ"), g.tr("Autumn", "Thu"), g.tr("Winter", "Đông")}
	season := seasons[max(0, (g.state.Day-1)/7)%4]
	fill(s, w-265, 10, 255, 47, deep)
	g.clockGlyph(s, w-245, 32, g.state.Clock)
	g.label(s, w-229, 14, fmt.Sprintf("%s   ·   %s %d", season, g.tr("Day", "Ngày"), g.state.Day), 16, cream)
	g.fitLabel(s, w-229, 36, 210, timeText(g.state.Clock)+"  ·  "+g.weatherName(studioSky(g.state.Day, 0))+"  ·  "+fmt.Sprintf("%d %s", g.state.Coins, g.tr("coins", "xu")), 12, mint)
	if g.overview {
		g.center(s, w/2, 19, g.tr("OVERVIEW   [Z]", "TOÀN CẢNH   [Z]"), 13, deep)
	}
	g.drawDock(s, h)
	g.referenceHUD(s)
	if g.menu == playing {
		g.favorHUD(s)
	}
	if g.opt.Demo {
		g.practiceHUD(s)
	}
	g.systemChips(s)
	if h := g.activityChip(); h != 0 {
		label, key := g.tr("Chest", "Rương"), "B"
		if h == 82 {
			label, key = g.tr("Animal care", "Vật nuôi"), "Y"
		}
		if g.activePad {
			if h == 81 {
				key = "LB+B"
			} else {
				key = "RB+Y"
			}
		}
		g.dockButton(s, g.chipRect(), h, label, key)
	}
}
func icon(s *ebiten.Image, x, y float64, id int) {
	if id == 0 {
		fill(s, x-6, y-2, 12, 8, track)
		for i := 0; i < 4; i++ {
			fill(s, x-6+float64(i)*3, y-8-float64(i%2)*2, 2, 8, track)
		}
		return
	}
	if (id >= 1 && id <= 4) || (id >= 18 && id <= 20) {
		fill(s, x-6, y-9, 12, 18, cream)
		fill(s, x-6, y-9, 12, 4, []rgb{leaf, gold, clay, water}[id%4])
		dot(s, x, y+1, 3, moss)
		return
	}
	if id == 14 {
		fill(s, x-6, y-5, 12, 13, wood)
		fill(s, x-5, y-8, 10, 4, track)
		fill(s, x-2, y-1, 4, 4, cream)
		return
	}
	col := []rgb{maize, clay, mint, gold, cream}
	dot(s, x, y+1, 7, col[max(0, id-5)%len(col)])
	stroke(s, x-1, y-5, x+3, y-9, 2, leaf)
}
func (g *Game) modal(s *ebiten.Image) {
	w := float64(g.w)
	fill(s, 0, 0, w, 600, rgb{30, 39, 30, 155})
	x := w/2 - 242.
	fill(s, x+4, 166, 484, 262, rgb{30, 38, 30, 150})
	fill(s, x, 160, 484, 262, cream)
	border(s, x, 160, 484, 262, 3, deep)
	fill(s, x+18, 178, 5, 50, gold)
	ttl, a, b := "", "", ""
	lines := []string{}
	switch g.menu {
	case paused:
		ttl = g.tr("Take a break", "Tạm dừng")
		a = g.tr("Resume", "Tiếp tục")
		b = g.tr("Quit game", "Thoát game")
		lines = []string{g.tr("The farm clock is paused.", "Đồng hồ nông trại đang tạm dừng."), g.tr("F5 saves in Go profiles; Demo never writes progress.", "F5 lưu vào hồ sơ Go; Demo không bao giờ ghi tiến trình.")}
	case restore:
		ttl = g.tr("Load your Go profile?", "Tải lại hồ sơ Go?")
		a = g.tr("Keep playing", "Chơi tiếp")
		b = g.tr("Load", "Tải lại")
		lines = []string{g.tr("Unsaved changes in this session will be lost.", "Thay đổi chưa lưu trong lượt này sẽ mất."), g.tr("This does not read the original Odin save.", "Thao tác này không đọc bản lưu Odin.")}
	case help:
		ttl = g.tr("Field guide", "Hướng dẫn")
		a = g.tr("Back to farm", "Trở lại")
		b = g.tr("Close", "Đóng")
		lines = []string{g.tr("WASD / arrows: walk. Shift: sprint. Alt: slow walk.", "WASD / mũi tên: đi. Shift: chạy. Alt: đi chậm."), g.tr("1–9 or wheel: select. E / click: act when nearby.", "1–9 / con lăn: chọn. E / nhấp: tương tác khi ở gần."), g.tr("Gamepad: stick / D-pad, A to act, LB / RB to select.", "Tay cầm: cần / D-pad để đi, A thao tác, LB / RB chọn."), g.tr("Z: wide view. F2: language. F5 / F9: Go save / load.", "Z: toàn cảnh. F2: ngôn ngữ. F5 / F9: lưu / tải Go.")}
	}
	if g.menu == help {
		lines = append(lines, g.tr("B / LB+B: chest by house.  Y: animal care at pen.", "B / LB+B: rương cạnh nhà.  Y: vật nuôi tại chuồng."))
	}
	g.label(s, x+38, 177, g.tr("COZY HOLLOW   /   FIELD NOTES", "COZY HOLLOW   /   NHẬT KÝ"), 11, wood)
	g.label(s, x+38, 198, ttl, 23, deep)
	for n, l := range lines {
		g.fitLabel(s, x+30, 246+float64(n)*23, 425, l, 15, deep)
	}
	left, right := modalButtons(g.w)
	for n, btn := range []box{left, right} {
		active := g.safeChoice == (n == 0)
		c := trackDark
		tc := deep
		if active {
			c = deep
			tc = cream
		}
		fill(s, float64(btn.x), float64(btn.y), float64(btn.w), float64(btn.h), c)
		t := a
		if n == 1 {
			t = b
		}
		g.center(s, float64(btn.x+btn.w/2), float64(btn.y+8), t, 17, tc)
	}
}
