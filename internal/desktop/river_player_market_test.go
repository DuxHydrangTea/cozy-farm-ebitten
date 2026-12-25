package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"image"
	"math"
	"testing"
)

func marketQA(t *testing.T, scene string) *riverGame {
	t.Helper()
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene(scene); err != nil {
		t.Fatal(scene, err)
	}
	return g
}
func TestPlayerMarketSceneSelectors(t *testing.T) {
	for _, s := range []string{"market-stall-stock", "market-stall-preview", "market-stall-open", "market-stall-revenue", "market-stall-full", "market-fair-open", "market-fair-reward", "market-fair-full", "market-fair-claimed", "market-fair-calendar", "market-stall-world", "market-fair-world", "market-map"} {
		t.Run(s, func(t *testing.T) {
			g := marketQA(t, s)
			if !g.s.InTown() || g.s.ValidateEconomy() != nil {
				t.Fatal("invalid scene state")
			}
			b := g.marketButtons()
			for i, x := range b {
				if x.b.x < 116 || x.b.y < 72 || x.b.x+x.b.w > 1162 || x.b.y+x.b.h > 650 {
					t.Fatal("button outside panel", x)
				}
				for _, y := range b[i+1:] {
					if x.b.x < y.b.x+y.b.w && x.b.x+x.b.w > y.b.x && x.b.y < y.b.y+y.b.h && x.b.y+x.b.h > y.b.y {
						t.Fatal("button overlap", x, y)
					}
				}
			}
		})
	}
}
func marketButton(t *testing.T, g *riverGame, id int) (int, int) {
	t.Helper()
	for _, b := range g.marketButtons() {
		if b.id == id && b.enabled {
			return b.b.x + b.b.w/2, b.b.y + b.b.h/2
		}
	}
	t.Fatalf("missing enabled market button %d", id)
	return 0, 0
}
func marketClick(t *testing.T, g *riverGame, id int) {
	t.Helper()
	x, y := marketButton(t, g, id)
	g.marketPointer(x, y, true, false)
	g.marketPointer(x, y, false, true)
}
func TestPlayerMarketFreshConfirmAndSaveOverlay(t *testing.T) {
	g := marketQA(t, "market-fair-reward")
	s := g.s
	before, _ := json.Marshal(s)
	if g.marketPanel.focus != mkCancel {
		t.Fatal("unsafe preview focus")
	}
	// Repeated default action cancels rather than claiming.
	g.marketActivate(g.marketPanel.focus)
	after, _ := json.Marshal(s)
	if string(before) != string(after) {
		t.Fatal("default confirm mutated")
	}
	marketClick(t, g, mkClaim4)
	x, y := marketButton(t, g, mkConfirm)
	g.marketPointer(x, y, true, false)
	g.path = "only-test-synthetic"
	_, stop, err := g.beginRiverSaveFrame(false, true, func(string, *r.State) error { return errors.New("test denied") })
	if err != nil || !stop || !g.saveExit.open {
		t.Fatal("failed-close fixture")
	}
	if e := g.Update(); e != nil {
		t.Fatal(e)
	}
	g.stepRiverSaveExit(riverSaveExitInput{cancel: true})
	g.marketPointer(x, y, false, true)
	after, _ = json.Marshal(s)
	if string(before) != string(after) || g.marketPanel.ticket != nil || s.Stock[r.Bench] != 0 {
		t.Fatal("stale release claimed")
	}
	marketClick(t, g, mkClaim4)
	marketClick(t, g, mkConfirm)
	if s.Stock[r.Bench] != 1 || !s.FairMarketView().Instance(7).Claimed4 || s.Economy.TransactionSeq != 4 {
		t.Fatal("fresh claim failed")
	}
	g.marketPointer(x, y, false, true)
	if s.Stock[r.Bench] != 1 || s.Economy.TransactionSeq != 4 {
		t.Fatal("stale double receipt")
	}
}
func TestPlayerMarketPointerAndClock(t *testing.T) {
	g := marketQA(t, "market-stall-preview")
	s := g.s
	minute, seq := s.Minutes, s.Economy.TransactionSeq
	if g.marketPanel.ticket == nil {
		t.Fatal("no preview")
	}
	x, y := marketButton(t, g, mkConfirm)
	g.marketPointer(x, y, true, false)
	g.marketNavigate(1) // disarms mouse
	g.marketPointer(x, y, false, true)
	if s.Economy.TransactionSeq != seq || s.Minutes != minute {
		t.Fatal("mixed input mutated")
	}
	marketClick(t, g, mkConfirm)
	if s.Economy.TransactionSeq != seq+1 || s.PlayerMarketView().Slots[0].Quantity != 10 {
		t.Fatal("deposit did not commit")
	}
	marketClick(t, g, mkHours)
	marketClick(t, g, mkToggle)
	marketClick(t, g, mkConfirm)
	if !s.PlayerMarketView().IsOpen {
		t.Fatal("open action")
	}
	g.closePlayerMarket()
	s.Advance(9 * 60)
	m := s.PlayerMarketView()
	if m.IsOpen || m.Slots[0].Quantity+m.Slots[0].Sold != 10 {
		t.Fatal("time settlement")
	}
	ev := s.DrainMarketClockEvents()
	if len(ev.Sales) != len(m.Sales) {
		t.Fatal("sales not emitted exactly once")
	}
	if again := s.DrainMarketClockEvents(); len(again.Sales) > 0 {
		t.Fatal("replayed sales")
	}
}

func TestPlayerMarketRoutesAtBusyHours(t *testing.T) {
	for _, minute := range []int{360, 540, 780, 1020} {
		g := farmCheckGame()
		g.s.Minutes = 6*r.Day + minute
		g.s.Player = r.FarmTownGate().Center()
		if !g.travelTown() {
			t.Fatal("gate")
		}
		for _, dest := range []struct {
			p    r.Cell
			mode r.MarketMode
		}{{r.At(31, 12), r.MarketStallMode}, {r.At(12, 13), r.MarketFairMode}} {
			if err := g.townQAWalk(dest.p); err != nil {
				t.Fatal(minute, err)
			}
			if g.s.NearbyMarket() != dest.mode || !g.s.Fits(g.s.Player) {
				t.Fatal("wrong venue", minute, dest)
			}
			g.stepTown(riverInput{act: true}, false)
			if g.marketPanel.mode != dest.mode {
				t.Fatal("interaction", minute, dest)
			}
			g.closePlayerMarket()
		}
	}
}

// Regression for native clipping at y647: use the actual face's metrics,
// conservative pixel coverage after letterboxing, and every panel state.
func TestPlayerMarketFooterBothViewports(t *testing.T) {
	for _, scene := range []string{"market-stall-stock", "market-stall-preview", "market-stall-open", "market-stall-revenue", "market-stall-full", "market-fair-open", "market-fair-reward", "market-fair-full", "market-fair-claimed", "market-fair-calendar"} {
		t.Run(scene, func(t *testing.T) {
			g := marketQA(t, scene)
			g.ui = &Game{font: riverMetricsTestFont(t), riverMetrics: &riverTextMetrics{}}
			lw, lh := g.Layout(960, 600)
			w, h := text.Measure(marketHelpText, g.ui.labelFace(marketHelpSize), 0)
			if w > 992 || marketHelpY+h+12 > marketPanelBottom-5 ||
				marketHelpY-marketReceiptY-marketReceiptH < 8 {
				t.Fatalf("footer lacks padding: %.1fx%.1f", w, h)
			}
			for _, button := range g.marketButtons() {
				if button.b.y+button.b.h+2 >= marketReceiptY {
					t.Fatalf("button/pulse overlaps receipt: %+v", button)
				}
			}
			for _, screen := range [][2]int{{960, 600}, {1280, 720}} {
				scale := math.Min(float64(screen[0])/float64(lw), float64(screen[1])/float64(lh))
				offset := (float64(screen[1]) - float64(lh)*scale) / 2
				footerBottom := math.Ceil(offset + (marketHelpY+h)*scale)
				innerBottom := math.Floor(offset + (marketPanelBottom-5)*scale)
				if innerBottom-footerBottom < 8 || marketHelpSize*scale < 12 {
					t.Fatalf("clipped help at %v: %.1f..%.1f", screen, footerBottom, innerBottom)
				}
			}
		})
	}
}

func TestPlayerMarketTownPinSeparation(t *testing.T) {
	town := &rc.Active().Town
	_, _, hasGarden := rc.CommunityGardenLandmark(town)
	x, y, w, h, tile := townMapGeometry(town.Cols, town.Rows)
	type mark struct {
		key string
		p   r.Cell
	}
	var marks []mark
	for _, f := range town.Fixtures {
		if !townMapFixtureHasPin(f, hasGarden) {
			continue
		}
		key := map[string]string{"seed_shop": "G", "produce_market": "C", "blacksmith": "R"}[f.Service]
		if f.Service == "talk" {
			key = map[string]string{r.PlayerStallVenue: "Q", r.ProduceFairVenue: "H", r.KitchenVenue: "B"}[f.ID]
		}
		if key == "" {
			key = "N"
		}
		marks = append(marks, mark{key, townPt(*f.Approach)})
	}
	marks = append(marks, mark{"V", r.TownExit()})
	for i, v := range town.Landmarks {
		marks = append(marks, mark{fmt.Sprint(i + 1), townPt(v.Cell)})
	}
	for _, spot := range r.FishingSpots() {
		if spot.ID == r.FishingTownPond {
			marks = append(marks, mark{"F", spot.Stance})
		}
	}
	for _, size := range [][2]int{{960, 600}, {1280, 720}} {
		scale := math.Min(float64(size[0])/1280., float64(size[1])/720.)
		ox, oy := (float64(size[0])-1280*scale)/2, (float64(size[1])-720*scale)/2
		project := func(a, b, c, d float64) image.Rectangle {
			return image.Rect(int(math.Floor(ox+a*scale)), int(math.Floor(oy+b*scale)),
				int(math.Ceil(ox+c*scale)), int(math.Ceil(oy+d*scale)))
		}
		rects := map[string]image.Rectangle{}
		area := project(x-4, y-4, x+w+4, y+h+4)
		for _, m := range marks {
			v := m.p.Center()
			ax, ay := x+v.X/r.Tile*tile, y+v.Y/r.Tile*tile
			px, py := townMapPinBox(ax, ay, m.key)
			b := project(px-10, py-11, px+11, py+11)
			if !b.In(area) {
				t.Fatalf("%v pin %s outside map %v", size, m.key, b)
			}
			for k, other := range rects {
				if b.Overlaps(other) {
					t.Fatalf("%v pins %s/%s overlap %v %v", size, m.key, k, b, other)
				}
			}
			rects[m.key] = b
		}
		for _, key := range []string{"F", "3", "4", "Q", "H", "G", "B"} {
			if rects[key].Empty() {
				t.Fatal("missing key", key)
			}
		}
	}
}
