package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"slices"
)

const (
	rhBuild = 10 + iota
	rhAct
	rhSave
	rhHelp
	rhUpgrade
	rhBuy
	rhCraft
	rhMove
	rhRemove
	rhCancel
	rhRow = 30
)

type riverControl struct {
	id         int
	b          box
	label, key string
}

var riverTray = box{120, 602, 1040, 106}
var riverBack = riverControl{rhHelp, box{885, 570, 156, 42}, "Trở về", "F1"}

func (g *riverGame) catalogStart() int {
	return max(0, min(len(r.Buildable)-12, slices.Index(r.Buildable, g.kind)-6))
}
func (g *riverGame) controlsHUD() []riverControl {
	if g.help {
		return []riverControl{riverBack}
	}
	if g.build {
		return []riverControl{
			{rhBuy, box{135, 651, 150, 43}, "Mua", "P"},
			{rhCraft, box{291, 651, 157, 43}, "Chế tạo", "C"},
			{rhMove, box{454, 651, 160, 43}, "Di dời", "M"},
			{rhRemove, box{620, 651, 160, 43}, "Thu hồi", "R"},
			{rhCancel, box{786, 651, 175, 43}, "Hủy", "Esc"},
			{rhBuild, box{967, 651, 177, 43}, "Đóng kho", "B"},
		}
	}
	save := "Lưu"
	if g.path == "" {
		save = "Không lưu"
	}
	a := []riverControl{
		{rhBuild, box{680, 613, 150, 40}, "Xây dựng", "B"},
		{rhAct, box{836, 613, 155, 40}, "Tương tác", "E"},
		{rhSave, box{997, 613, 150, 40}, save, "F5"},
		{rhUpgrade, box{680, 658, 311, 40}, "Nâng bình  ·  25 xu", "U"},
		{rhHelp, box{997, 658, 150, 40}, "Trợ giúp", "F1"},
	}
	if g.s.Level >= 4 {
		a[3].label = "Bình đã tối đa"
	}
	for i, name := range r.Tools {
		a = append(a, riverControl{i + 1, box{134 + i*108, 614, 102, 83}, name, fmt.Sprint(i + 1)})
	}
	return a
}
func (g *riverGame) hitHUD(x, y int) int {
	for _, c := range g.controlsHUD() {
		if c.b.contains(x, y) {
			return c.id
		}
	}
	if g.help {
		return -1
	}
	if g.build && (box{22, 112, 267, 419}).contains(x, y) {
		if y >= 158 && y < 470 {
			return rhRow + (y-158)/26
		}
		return -1
	}
	if riverTray.contains(x, y) || (box{22, 20, 306, 70}).contains(x, y) || (box{972, 20, 285, 70}).contains(x, y) || (box{342, 21, 598, 42}).contains(x, y) {
		return -1
	}
	return 0
}
func (g *riverGame) hoverHUD() int { return g.hoveredHUD }

// The surface that receives the press owns the entire drag. Crossing the
// toolbar cancels a world charge rather than firing at the player's feet.
func (g *riverGame) routeMouse(in *riverInput, x, y int, press, down, release bool) (bool, int) {
	hit := g.hitHUD(x, y)
	if press {
		g.pressedHUD = hit
		g.mouseWorld = hit == 0
		if g.mouseWorld {
			switch g.armedHUD {
			case rhMove:
				in.move = true
			case rhRemove:
				in.remove = true
			default:
				in.use = true
			}
			g.armedHUD = 0
		}
	}
	over := hit != 0 || g.pressedHUD != 0
	if g.mouseWorld && hit != 0 {
		g.held = 0
		g.mouseWorld = false
	}
	in.down = in.down || g.mouseWorld && down
	if !release {
		return over, 0
	}
	prev := g.pressedHUD
	g.pressedHUD = 0
	g.mouseWorld = false
	if hit <= 0 || prev != hit {
		return over, 0
	}
	if hit == rhCancel && g.armedHUD != 0 {
		g.armedHUD = 0
		return true, hit
	}
	if !g.help && g.moving >= 0 && g.build && hit != rhCancel && hit != rhBuild {
		g.say("Đặt vật thể hoặc hủy di dời trước")
		return true, 0
	}
	g.armedHUD = 0
	switch hit {
	case rhBuild:
		if g.moving >= 0 {
			g.moving = -1
		}
		in.build = true
	case rhAct:
		in.act = true
	case rhUpgrade:
		in.upgrade = true
	case rhBuy:
		in.buy = true
	case rhCraft:
		in.craft = true
	case rhCancel:
		in.cancel = true
	case rhMove, rhRemove:
		g.armedHUD = hit
	case rhHelp, rhSave:
		return true, hit
	default:
		if hit >= rhRow {
			g.kind = r.Buildable[g.catalogStart()+hit-rhRow]
		} else {
			in.number = hit
		}
	}
	return true, hit
}

func (g *riverGame) riverStatus(dst *e.Image) {
	s, u := g.s, g.ui
	bevel(dst, 22, 20, 306, 70, paper)
	u.label(dst, 39, 25, fmt.Sprintf("Ngày %02d     •     %02d:%02d", s.Minutes/r.Day+1, s.Minutes%r.Day/60, s.Minutes%60), 22, bark)
	u.fitLabel(dst, 39, 55, 271, fmt.Sprintf("%s   /   %d xu   /   %d vật liệu", r.Weather[s.Phase], s.Coins, s.Wood), 16, bark)
	bevel(dst, 972, 20, 285, 70, paper)
	u.label(dst, 990, 28, fmt.Sprintf("Bình  %d / %d     •     Cấp %d", s.Can, s.Capacity(), s.Level+1), 19, bark)
	fill(dst, 990, 60, 249, 14, bark)
	fill(dst, 992, 62, 245, 10, deep)
	w := 245 * float64(s.Can) / float64(s.Capacity())
	fill(dst, 992, 62, w, 10, rgb{49, 154, 203, 255})
	fill(dst, 992, 62, w, 3, rgb{151, 236, 244, 255})
}
func (g *riverGame) riverButton(dst *e.Image, c riverControl) {
	b := c.b
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	color := paper
	if g.hoverHUD() == c.id {
		color = white
		if g.pressedHUD == c.id {
			y += 2
		}
	}
	tool := c.id >= 1 && c.id <= 5
	if tool && int(g.tool) == c.id-1 || g.armedHUD == c.id {
		color = honey
		y -= 4
		fill(dst, x+3, y-2, w-6, h+4, maize)
	}
	bevel(dst, x, y, w, h, color)
	u := g.ui
	if tool {
		riverGlyph(dst, c.id, x+33, y+10)
		u.center(dst, x+w/2, y+51, c.label, 17, bark)
		fill(dst, x+5, y+5, 20, 21, bark)
		u.center(dst, x+15, y+5, c.key, 14, paper)
	} else {
		kw := max(24., u.measure(c.key, 13)+12)
		fill(dst, x+w-kw-9, y+8, kw, 22, bark)
		u.center(dst, x+w-kw/2-9, y+9, c.key, 13, paper)
		u.fitLabel(dst, x+13, y+7, w-kw-29, c.label, 17, bark)
	}
}
func (g *riverGame) riverDock(dst *e.Image) {
	bevel(dst, float64(riverTray.x), float64(riverTray.y), float64(riverTray.w), float64(riverTray.h), oak)
	for _, c := range g.controlsHUD() {
		if !g.help {
			g.riverButton(dst, c)
		}
	}
	if g.build {
		text := g.problem
		if text == "" {
			text = "Nhấp vào bản đồ để đặt"
		}
		if g.armedHUD == rhMove {
			text = "Chọn vật thể cần di dời"
		}
		if g.armedHUD == rhRemove {
			text = "Chọn vật thể cần thu hồi"
		}
		fill(dst, 135, 613, 1009, 32, deep)
		g.ui.fitLabel(dst, 150, 617, 978, r.Catalog[g.preview.Kind].Name+"   •   "+text, 17, paper)
	} else if id := g.hoverHUD(); id >= 1 && id <= 5 {
		hint := [5]string{"Cuốc để chuẩn bị đất", "Gieo lúa trên đất đã cuốc", "Giữ chuột để tưới nhiều ô", "Gặt lúa chín và bán tự động", "Dọn cây và đá để lấy vật liệu"}[id-1]
		fill(dst, 136, 560, 534, 36, deep)
		g.ui.center(dst, 403, 565, hint, 17, paper)
	}
}

// Original 12-pixel tool silhouettes, drawn at integer scale.
func riverGlyph(dst *e.Image, id int, x, y float64) {
	icons := [5][12]string{
		{"      ####  ", "     #sssw# ", "    #sssww# ", "    #sw##w# ", "     #w# #s#", "    #w#  #s#", "   #w#    # ", "  #w#       ", " #w#        ", "#w#         ", " #          ", "            "},
		{"     ##  ## ", "    #gg##g# ", "     ##g##  ", "  ####g###  ", " #wwwwwwww# ", "  #pppppp#  ", "  #ppggpp#  ", "  #pgggpp#  ", "  #ppgppp#  ", "  #wwwwww#  ", "  ########  ", "            "},
		{"    ####    ", "   #bbbb#   ", "   #b##b#   ", "## #######  ", "#b##bbbbb## ", " #bbbaaaab# ", "  #bbbbb#b# ", "   #bbbb##  ", "   #bbbb#   ", "   ######   ", "            ", "            "},
		{"     #####  ", "    #sssss# ", "   #ss###ss#", "   #s#   #s#", "    #    #s#", "        #ss#", "      ##ss# ", "     #w###  ", "    #w#     ", "   #w#      ", "  #w#       ", "   #        "},
		{"     ##     ", "    #ss###  ", "    #sssw#  ", "   #sssw#   ", "   #ss#w#   ", "    ##w#    ", "    #w#     ", "   #w#      ", "  #w#       ", " #w#        ", "#w#         ", " #          "},
	}
	for row, line := range icons[id-1] {
		for col, ch := range line {
			c := bark
			switch ch {
			case ' ':
				continue
			case 's':
				c = rgb{184, 210, 222, 255}
			case 'w':
				c = oak
			case 'g':
				c = moss
			case 'p':
				c = white
			case 'b':
				c = rgb{41, 141, 190, 255}
			case 'a':
				c = rgb{141, 228, 244, 255}
			}
			fill(dst, x+3*float64(col), y+3*float64(row), 3, 3, c)
		}
	}
}
