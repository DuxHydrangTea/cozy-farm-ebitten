package desktop

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func penUIBytes(t *testing.T, s *r.State) []byte {
	t.Helper()
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func flexiblePenUIFixture(t *testing.T) (*riverGame, int, r.Cell) {
	t.Helper()
	g := farmCheckGame()
	s := g.s
	for i := len(s.Objects) - 1; i >= 0; i-- {
		o := s.Objects[i]
		if !o.Kind.Interactive() && o.Foot.Row >= 69 && o.Foot.Row <= 93 && o.Foot.Col >= 108 && o.Foot.Col <= 136 {
			s.Remove(i)
		}
	}
	s.Coins = 9999
	s.Wood = 999
	s.Economy.Bag[r.StoneItem] = 99
	s.Stock[r.Barn] = 1
	s.Stock[r.Fence] = 100
	s.Stock[r.Gate] = 10
	foot := r.At(76, 122)
	g.build = true
	g.kind = r.Barn
	g.aim = foot
	g.penBuild.custom = true
	g.construction(riverInput{}, 0, 0)
	if !g.preview.IsCustomPen() || s.Index(foot) >= 0 {
		t.Fatal("preview wrote house or not custom")
	}
	g.construction(riverInput{use: true}, 0, 0)
	idx := s.Index(foot)
	if idx < 0 || !s.Objects[idx].IsCustomPen() {
		t.Fatal("custom placement", g.problem)
	}
	gate := r.At(87, 122)
	if why := s.Place(r.Object{Kind: r.Gate, Foot: gate}, -1, true); why != "" {
		t.Fatal(why)
	}
	for row := 72; row <= 87; row++ {
		for col := 112; col <= 132; col++ {
			p := r.At(row, col)
			if (row == 72 || row == 87 || col == 112 || col == 132) && p != gate {
				if w := s.Place(r.Object{Kind: r.Fence, Foot: p}, -1, true); w != "" {
					t.Fatalf("%v: %s", p, w)
				}
			}
		}
	}
	s.Player = s.Objects[idx].Door().Center()
	g.openFarmPanel(farmPen, idx)
	return g, idx, r.At(72, 118)
}
func TestFlexiblePenUIPanelTiersAndPurchase(t *testing.T) {
	g, i, _ := flexiblePenUIFixture(t)
	s := g.s
	for level := 1; level <= 3; level++ {
		v, _ := g.panelPenStatus()
		if v.Level != level || v.Capacity != 4*level {
			t.Fatalf("level %d %+v", level, v)
		}
		for len(s.Objects[i].Herd) < v.Capacity {
			before := penUIBytes(t, s)
			farmClick(t, g, fAct+2)
			if !bytes.Equal(before, penUIBytes(t, s)) || g.farmPanel.penTicket == nil || !g.farmPanel.confirm {
				t.Fatal("preview spent or absent")
			}
			farmClick(t, g, fAct+2)
			if g.farmPanel.penTicket != nil || g.farmPanel.confirm {
				t.Fatal("ticket survived commit")
			}
		}
		if h := g.farmHit(farmActionBox(2).x+1, farmActionBox(2).y+1); h != 0 {
			t.Fatal("full buy clickable")
		}
		if level < 3 {
			before := penUIBytes(t, s)
			farmClick(t, g, fAct+4)
			if !bytes.Equal(before, penUIBytes(t, s)) {
				t.Fatal("upgrade preview mutated")
			}
			farmClick(t, g, fAct+4)
		}
	}
	v, _ := g.panelPenStatus()
	if v.HerdCount != 12 || v.Level != 3 {
		t.Fatal(v)
	}
	if h := g.farmHit(farmActionBox(4).x+1, farmActionBox(4).y+1); h != 0 {
		t.Fatal("max tier upgrade clickable")
	}
	for a := 0; a < 12; a++ {
		x := penCardBox(a)
		if x.x < 145 || x.y < 215 || x.x+x.w > 726 || x.y+x.h > 533 {
			t.Fatal("card overflow", a, x)
		}
		for b := a + 1; b < 12; b++ {
			y := penCardBox(b)
			if x.x < y.x+y.w && y.x < x.x+x.w && x.y < y.y+y.h && y.y < x.y+x.h {
				t.Fatal("card overlap", a, b)
			}
		}
	}
}
func TestFlexiblePenUIStaleAndCancel(t *testing.T) {
	for _, name := range []string{"focus", "close", "wallet", "layout", "walk", "saveExit", "reload", "otherButton"} {
		t.Run(name, func(t *testing.T) {
			g := farmCheckGame()
			s := g.s
			i := -1
			for j, o := range s.Objects {
				if o.Kind == r.Coop {
					i = j
					break
				}
			}
			s.Player = s.Objects[i].Door().Center()
			g.openFarmPanel(farmPen, i)
			farmClick(t, g, fAct+2)
			ticket := g.farmPanel.penTicket
			if ticket == nil {
				t.Fatal("missing ticket")
			}
			switch name {
			case "focus":
				g.farmNavigate(-1, 0)
			case "close":
				g.farmActivate(fClose)
			case "wallet":
				s.Coins++
			case "layout":
				s.InvalidatePenLayout()
			case "walk":
				s.Player = r.At(10, 10).Center()
				g.validatePenUIContext()
			case "saveExit":
				g.interruptFarmPanelInput()
			case "reload":
				b := penUIBytes(t, s)
				if err := json.Unmarshal(b, s); err != nil {
					t.Fatal(err)
				}
				if err := s.ValidateLoaded(); err != nil {
					t.Fatal(err)
				}
				g.validatePenUIContext()
			case "otherButton":
				g.farmPointer(farmActionBox(0).x+2, farmActionBox(0).y+2, true, false)
			}
			before := penUIBytes(t, s)
			if name == "wallet" {
				g.farmActivate(fAct + 2)
			} else if name == "layout" {
				g.validatePenUIContext()
			}
			if _, err := s.CommitPenAction(ticket); err == nil {
				t.Fatal("old ticket committed", name)
			}
			if !bytes.Equal(before, penUIBytes(t, s)) {
				t.Fatal("stale ticket mutated save")
			}
		})
	}
}
func TestFlexiblePenUIReclaimWarnsAndPreservesHerd(t *testing.T) {
	g, i, gap := flexiblePenUIFixture(t)
	s := g.s
	farmClick(t, g, fAct+2)
	farmClick(t, g, fAct+2)
	before, _ := s.PenStatusAt(i)
	if before.HerdCount != 1 || before.Capacity != 4 {
		t.Fatal(before)
	}
	g.farmActivate(fClose)
	g.build = true
	g.kind = r.Fence
	g.aim = gap
	raw := penUIBytes(t, s)
	g.construction(riverInput{remove: true}, 0, 0)
	if !g.penBuild.armed || s.Index(gap) < 0 || !bytes.Equal(raw, penUIBytes(t, s)) {
		t.Fatal("first reclaim did not safely confirm")
	}
	g.frame++
	g.construction(riverInput{}, 0, 0)
	g.frame++
	g.construction(riverInput{remove: true}, 0, 0)
	if s.Index(gap) >= 0 {
		t.Fatal("second reclaim failed")
	}
	i = s.Index(before.Ref.Foot)
	after, _ := s.PenStatusAt(i)
	if after.Capacity != 0 || after.HerdCount != 1 {
		t.Fatal(after)
	}
	if !strings.Contains(penHudLabel(after, true), "1/0") {
		t.Fatal("wrong overcrowded label")
	}
	g.aim = gap
	g.construction(riverInput{use: true}, 0, 0)
	v, _ := s.PenStatusAt(s.Index(before.Ref.Foot))
	if v.Capacity != 4 || v.HerdCount != 1 {
		t.Fatal(v)
	}
}
func TestFlexiblePenUIReasonsBilingual(t *testing.T) {
	for _, why := range []r.PenReason{r.PenOpenBoundary, r.PenDiagonalGap, r.PenSharedRegion, r.PenNoGate, r.PenNoSafePath, r.PenStaleRef} {
		if penLayoutReason(why, true) == penLayoutReason(why, false) {
			t.Fatal("missing translation", why)
		}
	}
}

func TestFlexiblePenUIResponsivePagination(t *testing.T) {
	g, i, _ := flexiblePenUIFixture(t)
	s := g.s
	for level := 1; level <= 3; level++ {
		for range 4 {
			if !s.BuyAnimal(i) {
				t.Fatal("buy")
			}
		}
		if level < 3 {
			ref, _ := s.PenRefAt(i)
			ticket, err := s.BeginPenAction(ref, r.PenUpgrade)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.CommitPenAction(ticket); err != nil {
				t.Fatal(err)
			}
		}
	}
	g.openFarmPanel(farmPen, i)
	for _, tc := range []struct{ w, cols, pages int }{{1280, 4, 1}, {960, 3, 2}, {840, 2, 3}} {
		g.Layout(tc.w, 720)
		if g.penPanelCols() != tc.cols || g.farmPageCount() != tc.pages {
			t.Fatal(tc, g.penPanelCols(), g.farmPageCount())
		}
		for slot := 0; slot < g.penPanelPageSize(); slot++ {
			c := penPagedCardBox(slot, tc.cols)
			if c.x < 145 || c.x+c.w > 726 || c.y < 301 || c.y+c.h > 533 || (tc.pages > 1 && c.y+c.h > 492) {
				t.Fatal("overflow", tc, c)
			}
		}
		g.farmPanel.page = 0
		for n := 1; n < tc.pages; n++ {
			farmClick(t, g, fNext)
			if g.farmPanel.page != n {
				t.Fatal("page", tc, n)
			}
		}
		g.Layout(1920, 1080)
		g.validatePenUIContext()
		if g.farmPanel.page != 0 {
			t.Fatal("resize left stale page")
		}
	}
}

func TestFlexiblePenUICustomIDExhaustionNeverPlacesStandard(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	s.NextPenID = ^uint64(0)
	s.Stock[r.Coop] = 1
	g.kind = r.Coop
	g.build = true
	g.penBuild.custom = true
	g.aim = r.At(76, 122)
	raw := penUIBytes(t, s)
	g.construction(riverInput{use: true}, 0, 0)
	if !bytes.Equal(raw, penUIBytes(t, s)) || g.problem == "" || g.preview.Foot.Valid() {
		t.Fatal("failed custom proposal placed or previewed Standard", g.problem)
	}
}
func TestFlexiblePenUIConversionRequiresNewDoor(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	oldFoot := r.At(65, 105)
	for i := len(s.Objects) - 1; i >= 0; i-- {
		o := s.Objects[i]
		if !o.Kind.Interactive() && o.Foot.Row >= 51 && o.Foot.Row <= 73 && o.Foot.Col >= 94 && o.Foot.Col <= 116 {
			s.Remove(i)
		}
	}
	i := s.Index(oldFoot)
	if i < 0 {
		t.Fatal("starter coop missing")
	}
	oldDoor := s.Objects[i].Door().Center()
	s.Player = oldDoor
	s.Stock[r.Fence] = 100
	s.Stock[r.Gate] = 10
	s.Economy.Bag[r.RationItem] = 20
	g.openFarmPanel(farmPen, i)
	before := penUIBytes(t, s)
	farmClick(t, g, fAct+4)
	if g.farmPanel.penTicket == nil || !bytes.Equal(before, penUIBytes(t, s)) {
		t.Fatal("conversion preview changed data")
	}
	farmClick(t, g, fAct+4)
	i = s.Index(oldFoot.Add(-4, 0))
	if i < 0 || !s.Objects[i].IsCustomPen() || g.farmPanel.open || s.Player != oldDoor {
		t.Fatal("conversion failed to close panel at old gate")
	}
	raw := penUIBytes(t, s)
	g.openFarmPanel(farmPen, i) // direct stale UI entry, intentionally far from the new door
	for _, id := range []int{fAct, fAct + 1, fAct + 2, fAct + 3, fAct + 4} {
		g.farmActivate(id)
	}
	if !bytes.Equal(raw, penUIBytes(t, s)) {
		t.Fatal("remote action mutated world")
	}
	s.Player = s.Objects[i].Door().Center()
	g.openFarmPanel(farmPen, i)
	farmClick(t, g, fAct)
	if s.Objects[i].Feed == 0 {
		t.Fatal("valid new door no longer allows care")
	}
}
func TestFlexiblePenUIFocusLossCancelsPointerAndQuote(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	i := s.Index(r.At(65, 105))
	s.Player = s.Objects[i].Door().Center()
	g.openFarmPanel(farmPen, i)
	farmClick(t, g, fAct+2)
	ticket := g.farmPanel.penTicket
	b := farmActionBox(2)
	g.farmPointer(b.x+2, b.y+2, true, false)
	raw := penUIBytes(t, s)
	g.interruptFarmPanelInput()
	g.farmPointer(b.x+2, b.y+2, false, true)
	if _, err := s.CommitPenAction(ticket); err == nil || !bytes.Equal(raw, penUIBytes(t, s)) || g.farmPanel.penTicket != nil || g.farmPanel.focus != fTab+int(farmPen) {
		t.Fatal("focus-loss retained action")
	}
}
