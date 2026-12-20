package desktop

import "github.com/hajimehoshi/ebiten/v2"

const (
	bagChip      = 85
	calendarChip = 86
)

func (g *Game) systemChipBox(hit int) box {
	y := g.h - 67
	if hit == calendarChip {
		y += 32
	}
	return box{12, y, 125, 27}
}
func (g *Game) systemChipHit(x, y int) int {
	for _, id := range []int{bagChip, calendarChip} {
		if g.systemChipBox(id).contains(x, y) {
			return id
		}
	}
	return 0
}
func (g *Game) systemChips(s *ebiten.Image) {
	if g.menu != playing {
		return
	}
	for _, id := range []int{bagChip, calendarChip} {
		b := g.systemChipBox(id)
		txt := g.tr("I: inventory", "I: túi đồ")
		if id == calendarChip {
			txt = g.tr("C: calendar", "C: lịch mùa vụ")
		}
		if g.activePad {
			if id == bagChip {
				txt = g.tr("Y: inventory", "Y: túi đồ")
			} else {
				txt = g.tr("View: calendar", "View: lịch")
			}
		}
		fill(s, float64(b.x), float64(b.y), float64(b.w), float64(b.h), trackDark)
		g.fitLabel(s, float64(b.x+7), float64(b.y+5), float64(b.w-14), txt, 13, deep)
	}
}
