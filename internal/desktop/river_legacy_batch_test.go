package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverLegacyPhysicalStationRequiresStartConfirmationAndDisarmsRepeat(t *testing.T) {
	for _, kind := range []r.Kind{r.Mill, r.Windmill, r.Glass} {
		t.Run(r.Catalog[kind].Name, func(t *testing.T) {
			g, i := testRiverLegacyStation(t, kind)
			s := g.s
			wood, coins := s.Wood, s.Coins
			p, ok := g.legacyBatchPanel()
			if !ok || !p.CanStart || p.CanSell || s.Objects[i].Work != 0 || s.Wood != wood {
				t.Fatalf("opening spent materials or bad plan %+v", p)
			}
			buttons := g.legacyBatchButtons(p)
			start, sell := buttons[0], buttons[1]
			if start.id == sell.id || start.b.contains(sell.b.x+sell.b.w/2, sell.b.y+sell.b.h/2) {
				t.Fatal("start and sell must occupy different interaction targets")
			}
			farmClick(t, g, fLegacyStart)
			if !g.farmPanel.legacyStartArmed || s.Wood != wood || s.Objects[i].Work != 0 {
				t.Fatal("start without confirmation")
			}
			g.farmPointer(-1, -1, true, false)
			g.farmPointer(-1, -1, false, true)
			if g.farmPanel.legacyStartArmed {
				t.Fatal("leaving action kept stale confirmation")
			}
			farmClick(t, g, fLegacyStart)
			g.farmActivate(g.farmPanel.focus)
			if g.farmPanel.legacyStartArmed || s.Wood != wood-2 || s.Objects[i].Work != 6 || s.Coins != coins {
				t.Fatal("start did not charge exactly 2 materials")
			}
			running, _ := g.legacyBatchPanel()
			if running.MinutesLeft != 301 || !strings.Contains(legacyBatchLine(running), "11:00") {
				t.Fatalf("wrong displayed finish: %q", legacyBatchLine(running))
			}
			g.farmActivate(g.farmPanel.focus)
			s.Advance(301)
			farmClick(t, g, fLegacySell)
			for repeat := 0; repeat < 3; repeat++ {
				g.farmActivate(g.farmPanel.focus)
			}
			x, y := sell.b.x+sell.b.w/2, sell.b.y+sell.b.h/2
			g.farmPointer(x, y, true, false)
			g.farmPointer(x, y, false, true)
			if s.Wood != wood-2 || s.Coins != coins+12 || s.Objects[i].Work != 0 || s.Objects[i].Stored != 0 {
				t.Fatal("repeated keyboard, pad or pointer sale paid twice or started more work")
			}
		})
	}
}

func TestRiverLegacyStationMidnightStatusUsesTomorrow(t *testing.T) {
	g, i := testRiverLegacyStation(t, r.Glass)
	g.s.Minutes = r.Day - 1
	if !g.s.StartLegacyBatch(i) {
		t.Fatal("start")
	}
	p, ok := g.legacyBatchPanel()
	line := legacyBatchLine(p)
	if !ok || !strings.Contains(line, "05:00 mai") || !strings.Contains(line, "5 giờ 1 phút") {
		t.Fatalf("misleading midnight status: %q", line)
	}
}

func testRiverLegacyStation(t *testing.T, kind r.Kind) (*riverGame, int) {
	t.Helper()
	g := farmCheckGame()
	s := g.s
	s.Minutes = r.Day + 359
	s.Stock[kind] = 1
	for row := 53; row <= 76; row++ {
		for col := 72; col <= 121; col++ {
			o := r.Object{Kind: kind, Foot: r.At(row, col)}
			if !s.Fits(o.Door().Center()) || s.Place(o, -1, false) != "" || s.Place(o, -1, true) != "" {
				continue
			}
			i := s.Index(o.Foot)
			mode := farmWorkshop
			if kind == r.Glass {
				mode = farmShop
			}
			s.Player = o.Door().Center()
			g.openFarmPanel(mode, i)
			return g, i
		}
	}
	t.Fatalf("no placeable legacy station %v", kind)
	return nil, -1
}
