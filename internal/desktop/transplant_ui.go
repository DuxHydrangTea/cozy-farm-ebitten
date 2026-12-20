package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
)

func (g *Game) transBox(id int) box {
	r := g.navFrame()
	switch id {
	case 1:
		return box{r.x + r.w - 197, r.y + 472, 173, 34}
	case 2:
		return box{r.x + 30, r.y + 460, 145, 34}
	case 3:
		return box{r.x + r.w - 200, r.y + 460, 168, 34}
	}
	return box{}
}

const transOffset = 900

func (g *Game) transplantStep(i input) bool {
	v := &g.navView
	if v.transWait {
		if !i.transplant && !i.confirm && !i.ok && !i.mouseHold && !i.click && !i.padHeld {
			v.transWait = false
		}
		return true
	}
	h := 0
	if v.transplant.Active {
		if !v.transplant.Valid(&g.state) || i.back || i.pause || i.transplant || i.load || i.save {
			v.transplant = nav.Transplant{}
			v.transWait = true
			g.pressedButton = 0
			return true
		}
		for n := 0; n < farm.PlotCapacity(g.state.Level); n++ {
			if v.transplant.Available(&g.state, n) && g.navBox(navPlots+n).contains(i.mx, i.my) {
				h = transOffset + 10 + n
				break
			}
		}
		for _, b := range []int{2, 3} {
			if g.transBox(b).contains(i.mx, i.my) {
				h = transOffset + b
				break
			}
		}
		if i.click || i.release {
			if v.painted && g.clickButton(i, h) {
				switch {
				case h == transOffset+2:
					v.transplant = nav.Transplant{}
					v.transWait = true
				case h == transOffset+3:
					if v.transplant.Commit(&g.state, &v.board, &v.guide.Mark) {
						g.note(g.tr("Transplanted. Growth and fertilizer kept.", "Đã dời cây. Giữ nguyên mức lớn và phân bón."))
						v.transWait = true
					}
				case h >= transOffset+10:
					v.transplant.Pick(&g.state, h-transOffset-10)
				}
			}
			return true
		}
		dx, dy := 0, 0
		switch {
		case i.up:
			dy = -1
		case i.down:
			dy = 1
		case i.bagLeft:
			dx = -1
		case i.bagRight:
			dx = 1
		}
		if dx != 0 || dy != 0 {
			v.transplant.Direction(&g.state, dx, dy)
			return true
		}
		if i.ok && v.painted && v.transplant.Commit(&g.state, &v.board, &v.guide.Mark) {
			g.note(g.tr("Transplanted. Growth and fertilizer kept.", "Đã dời cây. Giữ nguyên mức lớn và phân bón."))
			v.transWait = true
		}
		return true
	}
	if v.painted && g.transBox(1).contains(i.mx, i.my) {
		h = transOffset + 1
	}
	if i.transplant || h != 0 && (i.click || i.release) || g.pressedButton == transOffset+1 && i.release {
		if i.transplant || g.clickButton(i, h) {
			v.transplant = nav.BeginTransplant(&g.state, v.board)
			v.transWait = v.transplant.Active
			g.pressedButton = 0
			if !v.transplant.Active {
				g.note(g.tr("Stand near a growing crop and an empty adjacent plot.", "Đến gần một cây đang lớn và ô trống ngay cạnh."))
			}
		}
		return true
	}
	return false
}
func (g *Game) drawTransplant(s *ebiten.Image) {
	v := &g.navView
	r := g.navFrame()
	btt := func(id int, txt string, on bool) {
		b := g.transBox(id)
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		col := mint
		if on {
			col = maize
		}
		fill(s, x, y, w, h, col)
		border(s, x, y, w, h, 2, deep)
		g.fitLabel(s, x+8, y+8, w-16, txt, 15, ink)
	}
	if !v.transplant.Active {
		if v.board.Filter != nav.Pens {
			btt(1, g.tr("G / LT: transplant", "G / LT: dời cây"), nav.BeginTransplant(&g.state, v.board).Active)
		}
		return
	}
	x, y, w := float64(r.x), float64(r.y), float64(r.w)
	fill(s, x+13, y+97, w-26, 417, cream)
	g.fitLabel(s, x+25, y+105, w-50, fmt.Sprintf(g.tr("Move growing crop from plot %02d. Choose an empty side neighbor.", "Dời cây đang lớn từ ô %02d. Chọn ô trống chung cạnh."), v.transplant.From+1), 18, deep)
	for n := 0; n < farm.PlotCapacity(g.state.Level); n++ {
		if n == v.transplant.From {
			g.navButton(s, navPlots+n, fmt.Sprintf("%02d ·", n+1), false)
		} else if v.transplant.Available(&g.state, n) {
			g.navButton(s, navPlots+n, fmt.Sprintf("%02d", n+1), v.transplant.To == n)
		}
	}
	txt := g.tr("No destination selected. Nothing has moved.", "Chưa chọn ô đích. Cây vẫn ở chỗ cũ.")
	if v.transplant.To >= 0 {
		txt = fmt.Sprintf(g.tr("Plot %02d → %02d: growth and fertilizer are retained.", "Ô %02d → %02d: giữ nguyên mức lớn và phân bón."), v.transplant.From+1, v.transplant.To+1)
	}
	g.fitLabel(s, x+27, y+333, w-54, txt, 19, deep)
	g.fitLabel(s, x+27, y+387, w-54, g.tr("Arrows / D-pad: choose. Enter / A: move. Esc / B: cancel.", "Mũi tên / D-pad: chọn. Enter / A: dời cây. Esc / B: hủy."), 15, ink)
	btt(2, g.tr("Cancel", "Hủy"), v.transplant.To < 0)
	btt(3, g.tr("Move crop", "Dời cây"), v.transplant.To >= 0)
}
func (g *Game) setupTransplant(scene string) error {
	if scene != "transplant" && scene != "transplant-source" && scene != "transplant-moved" {
		return fmt.Errorf("unknown transplant scene")
	}
	g.state.Area = farm.Farm
	g.state.Level = 2
	g.state.Clock = 180
	g.state.Player = g.state.PlotPos(1)
	g.state.Plots[1] = farm.Plot{Crop: farm.CropBerry, Growth: .62, Fertilized: true}
	g.openNavigation(true)
	g.navView.board = nav.Board{Filter: nav.All, Plot: 1}
	g.navView.wait = false
	g.navView.transplant = nav.BeginTransplant(&g.state, g.navView.board)
	if !g.navView.transplant.Pick(&g.state, 2) {
		return fmt.Errorf("fixture has no reachable neighbor")
	}
	if scene == "transplant-source" {
		g.navLeave()
	}
	if scene == "transplant-moved" {
		if !g.navView.transplant.Commit(&g.state, &g.navView.board, &g.navView.guide.Mark) {
			return fmt.Errorf("fixture transplant refused")
		}
		g.navLeave()
	}
	return nil
}
