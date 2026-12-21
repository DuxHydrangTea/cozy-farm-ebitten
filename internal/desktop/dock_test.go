package desktop

import "testing"

func TestDockMouse(t *testing.T) {
	g := testDesktop()
	g.state.Player = g.state.PlotPos(0)
	click := func(b box, cancel bool) {
		i := input{slot: -1, mx: b.x + 8, my: b.y + 8, click: true, mouseHold: true}
		g.step(i)
		i.click = false
		i.mouseHold = false
		i.release = true
		if cancel {
			i.mx = 1
		}
		g.step(i)
	}
	click(slots(g.w, g.h)[1], false)
	if g.state.Slot != 1 {
		t.Fatal("seed selection")
	}
	click(g.useBox(), true)
	if g.state.Plots[0].Crop != 0 {
		t.Fatal("cancel planted")
	}
	click(g.useBox(), false)
	if g.state.Plots[0].Crop == 0 || g.state.Inv[1] != 5 {
		t.Fatal("mouse planting", g.menu, g.state.Inv[1])
	}
	g.state.Plots[0].Growth = 1
	click(g.useBox(), false)
	if g.state.Plots[0].Crop != 0 {
		t.Fatal("mouse harvest")
	}
	click(g.pauseBox(), false)
	if g.menu != paused {
		t.Fatal("pause")
	}
}
func TestDockLayout(t *testing.T) {
	g := testDesktop()
	for _, g.w = range []int{840, 960, 1200, 1440} {
		boxes := []box{g.pauseBox(), g.refWorldBox(), g.chipRect(), g.useBox(), g.systemChipBox(mapChip), g.systemChipBox(calendarChip), g.systemChipBox(bagChip)}
		slots := slots(g.w, g.h)
		boxes = append(boxes, slots[:]...)
		for n, b := range boxes {
			for _, a := range boxes[:n] {
				if a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h {
					t.Fatal(g.w, a, b)
				}
			}
		}
	}
}
