package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"strings"
	"testing"
)

func TestRiverPenCollectPartialMovesExactCapacityAndRehomesFocus(t *testing.T) {
	g := farmCheckGame()
	index := -1
	for i, pen := range g.s.Objects {
		if pen.Kind == r.Coop {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatal("missing test coop")
	}
	o := &g.s.Objects[index]
	o.Herd[0].Goods, o.Herd[1].Goods = 3, 3
	g.s.Economy.Bag = map[r.FarmItem]int{r.SeedItem(r.CropWheat): (r.BagSlots - 1) * r.StackLimit, r.EggItem: r.StackLimit - 2}
	g.s.Player = o.Door().Center()
	g.openFarmPanel(farmPen, index)
	if g.farmPanel.focus != fAct+1 {
		t.Fatal("available partial collect should receive the initial action focus")
	}
	b := farmActionBox(1)
	hit := func() int { return g.farmHit(b.x+1, b.y+1) }
	if hit() != fAct+1 || farmPenCollectLabel(g.s.PenCollection(index)) != "Thu 2 / 6" {
		t.Fatal("collect quote or mouse target inaccurate")
	}
	coins, herd := g.s.Coins, len(o.Herd)
	g.farmActivate(hit())
	if g.s.BagQty(r.EggItem) != r.StackLimit || o.Herd[0].Goods+o.Herd[1].Goods != 4 || g.farmPanel.focus != fTab+int(farmPen) {
		t.Fatal("partial collect wrong bag, quantity left, or focus")
	}
	if hit() != 0 || !strings.Contains(g.farmPanel.message, "còn 4 ở chuồng") {
		t.Fatal("zero capacity must disable mouse and explain what stays")
	}
	message := g.farmPanel.message
	for range 3 {
		g.farmActivate(g.farmPanel.focus)
	}
	if g.s.Coins != coins || len(o.Herd) != herd || !g.farmPanel.open || g.farmPanel.message != message || g.farmPanel.focus != fTab+int(farmPen) {
		t.Fatal("repeated confirmation bought/fed, closed, or changed the current message")
	}
	for _, v := range [][2]int{{0, 1}, {1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
		g.farmNavigate(v[0], v[1])
		if g.farmPanel.focus == fAct+1 {
			t.Fatal("directional focus entered the disabled collect action")
		}
	}
}
