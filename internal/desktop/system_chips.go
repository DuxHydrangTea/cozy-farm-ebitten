package desktop

import "github.com/hajimehoshi/ebiten/v2"

const (
	bagChip      = 85
	calendarChip = 86
	mapChip      = 87
)

func (g *Game) systemChipBox(hit int) box {
	y := g.h - 67
	if hit == mapChip {
		y -= 32
	}
	if hit == calendarChip {
		y += 32
	}
	return box{12, y, 125, 27}
}
func (g *Game) systemChipHit(x, y int) int {
	for _, id := range []int{bagChip, calendarChip, mapChip} {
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
	for _, id := range []int{bagChip, calendarChip, mapChip} {
		label, key := g.tr("Inventory", "Túi đồ"), "I"
		if id == mapChip {
			label, key = g.tr("Map", "Bản đồ"), "M"
		}
		if id == calendarChip {
			label, key = g.tr("Calendar", "Lịch mùa"), "C"
		}
		if g.activePad {
			key = map[int]string{bagChip: "Y", mapChip: "X", calendarChip: "View"}[id]
		}
		g.dockButton(s, g.systemChipBox(id), id, label, key)
	}
	key := "Esc"
	if g.activePad {
		key = "B"
	}
	g.dockButton(s, g.pauseBox(), dockPause, g.tr("Pause", "Tạm dừng"), key)
}
