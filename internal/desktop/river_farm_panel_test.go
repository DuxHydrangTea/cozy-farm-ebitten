package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"strings"
	"testing"
)

func farmCheckGame() *riverGame { return &riverGame{s: r.New(), moving: -1, tool: r.Sow} }
func farmClick(t *testing.T, g *riverGame, id int) {
	t.Helper()
	for _, b := range g.farmButtons() {
		if b.id == id {
			x, y := b.b.x+b.b.w/2, b.b.y+b.b.h/2
			if g.farmHit(x, y) != id {
				t.Fatalf("hit covered: %d", id)
			}
			g.farmPointer(x, y, true, false)
			g.farmPointer(x, y, false, true)
			return
		}
	}
	t.Fatalf("unavailable button %d", id)
}
func TestFarmPanelMouseAndController(t *testing.T) {
	g := farmCheckGame()
	var in riverInput
	g.routeMouse(&in, 1080, 176, true, true, false)
	_, cmd := g.routeMouse(&in, 1080, 176, false, false, true)
	if cmd != rhFarm || in.use || in.down {
		t.Fatalf("world input leaked: %d %+v", cmd, in)
	}
	g.openFarmPanel(farmShipping, -1)
	farmClick(t, g, fTab+int(farmShop))
	farmClick(t, g, fCell+1)
	if g.farmPanel.pick != r.CropTomato {
		t.Fatal("wrong shop cell")
	}
	coins := g.s.Coins
	farmClick(t, g, fAct)
	if !g.mapOpen || !g.mapPin.hasPin || g.mapPin.pin != r.FarmTownGate() || g.s.BagQty(r.SeedItem(r.CropTomato)) != 0 || g.s.Coins != coins {
		t.Fatal("farm seed guide spent funds or omitted the town gate")
	}
	g.closeRiverMap()
	g.openFarmPanel(farmShop, -1)
	g.farmPage(1)
	if g.farmPanel.page != 1 {
		t.Fatal("shop page")
	}
	g.farmNavigate(1, 0)
	if g.farmPanel.focus != fCell+1 {
		t.Fatal("d-pad focus", g.farmPanel.focus)
	}
	farmClick(t, g, fTab+int(farmWorkshop))
	farmClick(t, g, fAct+3)
	n := g.s.BagQty(r.RationItem)
	disabled := farmActionBox(3)
	x, y := disabled.x+disabled.w/2, disabled.y+disabled.h/2
	if g.farmHit(x, y) != 0 {
		t.Fatal("already cut fodder still accepts a click")
	}
	g.farmPointer(x, y, true, false)
	g.farmPointer(x, y, false, true)
	if g.s.BagQty(r.RationItem) != n {
		t.Fatal("repeated forage")
	}
	farmClick(t, g, fClose)
	if g.farmPanel.open {
		t.Fatal("close")
	}
}
func TestFarmPanelShippingSelectionAndDawn(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	k := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[k] = 12
	g.openFarmPanel(farmShipping, -1)
	for i, item := range g.farmPouch() {
		if item == k {
			farmClick(t, g, fCell+i)
		}
	}
	g.farmNavigate(1, 0) // Focus movements are never sales.
	if s.ShipQty(k) != 0 || s.Coins != 100 {
		t.Fatal("navigation mutated farm")
	}
	for i, item := range g.farmPouch() {
		if item == k {
			farmClick(t, g, fCell+i)
		}
	}
	farmClick(t, g, fAct+1)
	if !g.farmPanel.send.open || s.ShipmentValue() != 0 {
		t.Fatal("opening send quote modified ledger")
	}
	g.activateShippingSend(sendConfirm)
	if s.ShipmentValue() != 72 || s.Coins != 100 {
		t.Fatal("deposit paid early")
	}
	farmClick(t, g, fAct+2)
	if s.ShipmentValue() != 66 || s.BagQty(k) != 1 {
		t.Fatal("withdraw")
	}
	farmClick(t, g, fClose)
	before := s.Economy.LastPaidDay
	s.Advance(r.Day)
	g.farmPaymentNotice(before)
	if !strings.Contains(g.msg, "66 xu") || s.Coins != 166 || s.ShipQty(k) != 0 {
		t.Fatal("dawn notice", g.msg, s.Coins)
	}
}
func TestFarmPanelPlacePenActions(t *testing.T) {
	g := farmCheckGame()
	idx := -1
	for i, o := range g.s.Objects {
		if o.Kind == r.Coop {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("fixture coop")
	}
	o := &g.s.Objects[idx]
	g.s.Player = o.Door().Center()
	g.stepRiver(riverInput{act: true}, 0, 0, false)
	if g.farmPanel.mode != farmPen || g.farmPanel.object != idx {
		t.Fatal("E at coop did not open", g.farmPanel)
	}
	coins := g.s.Coins
	farmClick(t, g, fAct)
	if o.Feed != 6 || g.s.Coins != coins {
		t.Fatal("feed")
	}
	b := farmActionBox(1)
	hit := g.farmHit(b.x+1, b.y+1)
	if hit != 0 {
		t.Fatal("empty collect should not receive a mouse hit")
	}
	g.farmActivate(hit)
	if g.s.Coins != coins || len(o.Herd) != 2 {
		t.Fatal("empty collect bought animal")
	}
	farmClick(t, g, fAct+2)
	if g.s.Coins != coins || !g.farmPanel.confirm {
		t.Fatal("buy lacks review")
	}
	farmClick(t, g, fAct+2)
	if g.s.Coins != coins-36 || len(o.Herd) != 3 {
		t.Fatal("confirmed purchase")
	}
	farmClick(t, g, fClose)
	g.s.Advance(r.Day)
	g.openFarmPanel(farmPen, idx)
	farmClick(t, g, fAct+1)
	if g.s.BagQty(r.EggItem) != 3 {
		t.Fatal("collect")
	}
}
func TestFarmCardGeometryAndInspectReach(t *testing.T) {
	for _, x := range []int{0, 360, 640, 945, 1248} {
		for _, y := range []int{95, 225, 480, 562} {
			b := farmCardBox(x, y)
			if b.x < 0 || b.y < 90 || b.x+b.w > 1280 || b.y+b.h > 550 {
				t.Fatalf("offscreen or overlaps tray %v", b)
			}
			if x < b.x+b.w && x+32 > b.x && y < b.y+b.h && y+32 > b.y {
				t.Fatalf("obscures tile %v %d,%d", b, x, y)
			}
		}
	}
	g := farmCheckGame()
	g.pointer = true
	g.aim = r.At(-10, -10)
	g.mouseX, g.mouseY = 320, 320
	if c := g.farmInspectTarget(0, 0); c != r.At(10, 10) || g.aim.Valid() {
		t.Fatalf("passive hover became a use target: %v", c)
	}
	g.pointer = false
	g.aim = r.At(8, 5)
	if c := g.farmInspectTarget(0, 0); c != g.aim {
		t.Fatal("keyboard focus")
	}
}

func TestFarmPanelFocusAndDebugETA(t *testing.T) {
	g := farmCheckGame()
	idx := -1
	for i, o := range g.s.Objects {
		if o.Kind == r.Coop {
			idx = i
			break
		}
	}
	g.s.Economy.Bag[r.RationItem] = 0
	g.s.Objects[idx].Herd[0].Goods = 1
	g.openFarmPanel(farmPen, idx)
	if g.farmPanel.focus != fAct+1 {
		t.Fatal("initial focus should be collect when feed unavailable")
	}
	if got := farmRemaining(1, 120); !strings.Contains(got, "12 phút") || !strings.Contains(got, "×120") {
		t.Fatal(got)
	}
	if got := farmRemaining(3, 0); !strings.Contains(got, "3 ngày") || strings.Contains(got, "debug") {
		t.Fatal(got)
	}
}

func TestFarmPorchBinMouseKeyAndSleep(t *testing.T) {
	g := farmCheckGame()
	var home r.Object
	for _, o := range g.s.Objects {
		if o.Kind == r.House {
			home = o
			break
		}
	}
	bin := farmBinCell(home)
	if !home.Covers(bin) || bin == home.Door() {
		t.Fatal("bin must occupy porch, not door")
	}
	g.s.Player = bin.Add(1, 0).Center()
	g.dir = r.At(-1, 0)
	g.stepRiver(riverInput{act: true}, 0, 0, false)
	if !g.farmPanel.open || g.farmPanel.mode != farmShipping {
		t.Fatal("facing bin did not open")
	}
	g.farmActivate(fClose)
	g.pointer = true
	cam := g.cameraPixels()
	center := bin.Center()
	g.stepRiver(riverInput{use: true}, int(2*center.X)-cam.x, int(2*center.Y)-cam.y, false)
	if !g.farmPanel.open || g.farmPanel.mode != farmShipping {
		t.Fatal("click did not open bin")
	}
	g.farmActivate(fClose)
	g.pointer = false
	g.s.Player = home.Door().Center()
	g.dir = r.At(-1, 0)
	before := g.s.Minutes
	g.stepRiver(riverInput{act: true}, 0, 0, false)
	if g.farmPanel.open || g.s.Minutes <= before {
		t.Fatal("bin stole house sleep")
	}
	if i, near := g.farmBinAt(bin); i < 0 || !near {
		t.Fatal("bin disappeared after sleep")
	}
	g.s.Player = bin.Add(5, 0).Center()
	if i, near := g.farmBinAt(bin); i < 0 || near {
		t.Fatal("bin interaction from too far away")
	}
}
