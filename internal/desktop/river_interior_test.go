package desktop

import (
	"errors"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestInteriorRealCatalogScenesAndLayout(t *testing.T) {
	for _, scene := range []string{"interior-starter", "interior-empty", "interior-decorated", "interior-decorated-f8", "interior-preview", "interior-blocked", "interior-review"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			// Headless geometry/state only; native load still verifies PNGs and
			// alpha. Do not claim this synthetic flag rendered or audited art.
			g.interiorArtReady = true
			if err := g.prepareRiverFarmQAScene(scene); err != nil {
				t.Fatal(err)
			}
			if !g.s.InInterior() || g.path != "" || g.s.Validate() != nil {
				t.Fatal("bad prepared scene")
			}
			if scene == "interior-decorated-f8" && !g.riverCollisionVisible() {
				t.Fatal("F8 absent")
			}
		})
	}
	for _, size := range [][2]float64{{1280, 720}, {960, 600}} {
		scale := min(size[0]/1280, size[1]/720)
		dx, dy := (size[0]-1280*scale)/2, (size[1]-720*scale)/2
		boxes := []box{interiorRoomBox}
		for _, b := range interiorActionBoxes {
			boxes = append(boxes, b)
		}
		for i := range r.ActiveInteriorRoom().Decor {
			boxes = append(boxes, interiorItemBox(i))
		}
		for _, b := range boxes {
			if float64(b.x)*scale+dx < 0 || float64(b.x+b.w)*scale+dx > size[0] || float64(b.y)*scale+dy < 0 || float64(b.y+b.h)*scale+dy > size[1] {
				t.Fatal("clipping", b, size)
			}
		}
		for i := range r.ActiveInteriorRoom().Decor {
			a := interiorItemBox(i)
			if cropOverlap(a, interiorRoomBox) != 0 {
				t.Fatal("catalog covers world")
			}
			for j := i + 1; j < len(r.ActiveInteriorRoom().Decor); j++ {
				if cropOverlap(a, interiorItemBox(j)) != 0 {
					t.Fatal("row overlap")
				}
			}
			for _, id := range []int{interiorBuyButton, interiorPlaceButton, interiorMoveButton, interiorReclaimButton, interiorBackButton, interiorSaveButton} {
				if cropOverlap(a, interiorActionBoxes[id]) != 0 {
					t.Fatal("catalog/action overlap", i, id)
				}
			}
		}
	}
}
func TestInteriorInputPurchaseReclaimAndFreshReview(t *testing.T) {
	for _, mode := range []string{"mouse", "keyboard", "pad"} {
		t.Run(mode, func(t *testing.T) {
			g := farmCheckGame()
			g.interiorArtReady = true
			s := g.s
			s.Player = s.Objects[0].Door().Center()
			g.dir = r.At(-1, 0)
			before := s.Minutes
			if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil || !s.InInterior() || s.Minutes != before {
				t.Fatal("actual E/X did not enter", err)
			}
			seq := s.Economy.TransactionSeq
			step := func(in riverInteriorInput) bool { in.focused = true; return g.stepInterior(in) }
			click := func(b box) bool {
				x, y := b.x+b.w/2, b.y+b.h/2
				if step(riverInteriorInput{mx: x, my: y, press: true}) {
					t.Fatal("press committed")
				}
				return step(riverInteriorInput{mx: x, my: y, release: true})
			}
			step(riverInteriorInput{build: true})
			if mode == "mouse" {
				click(interiorItemBox(1))
				click(interiorActionBoxes[interiorBuyButton])
			} else if mode == "pad" {
				step(riverInteriorInput{next: true})
				step(riverInteriorInput{up: true})
				step(riverInteriorInput{use: true})
			} else {
				step(riverInteriorInput{next: true})
				step(riverInteriorInput{buy: true})
			}
			if g.interiorUI.ticket == nil {
				t.Fatal("no purchase review")
			}
			step(riverInteriorInput{use: true}) // default Back
			if s.Economy.TransactionSeq != seq || s.Coins != 100 || g.interiorUI.ticket != nil {
				t.Fatal("default confirmation bought")
			}
			step(riverInteriorInput{buy: true})
			old := g.interiorUI.ticket
			b := interiorActionBoxes[interiorAcceptQuote]
			step(riverInteriorInput{mx: b.x + 2, my: b.y + 2, press: true})
			g.stepInterior(riverInteriorInput{focused: false})
			if step(riverInteriorInput{mx: b.x + 2, my: b.y + 2, release: true}) {
				t.Fatal("focus stale release")
			}
			if _, err := s.CommitInterior(old); err == nil {
				t.Fatal("old quote replay")
			}
			step(riverInteriorInput{buy: true})
			if mode == "mouse" {
				if !click(b) {
					t.Fatal("mouse confirm")
				}
			} else {
				step(riverInteriorInput{right: true})
				if !step(riverInteriorInput{use: true}) {
					t.Fatal("key/pad confirm")
				}
			}
			if s.Economy.TransactionSeq != seq+1 || s.Coins != 82 || s.InteriorStock("interior.chair") != 1 {
				t.Fatal("actual purchase")
			}
			x, y := interiorScreenPoint(88, 112)
			step(riverInteriorInput{mx: int(x), my: int(y), press: true})
			step(riverInteriorInput{mx: int(x), my: int(y), release: true})
			g.previewInteriorAction(interiorPlaceButton)
			if g.interiorUI.ticket == nil {
				t.Fatal("placement review", g.interiorUI.message)
			}
			g.interruptInteriorInput()
			if s.InteriorStock("interior.chair") != 1 {
				t.Fatal("cancelled place lost item")
			}
			g.previewInteriorAction(interiorPlaceButton)
			step(riverInteriorInput{right: true})
			if !step(riverInteriorInput{use: true}) || len(s.InteriorPlacements()) != 2 || s.InteriorStock("interior.chair") != 0 {
				t.Fatal("place")
			}
			g.previewInteriorAction(interiorMoveButton)
			id := g.interiorUI.moving
			if id == 0 {
				t.Fatal("did not select stable furniture")
			}
			x, y = interiorScreenPoint(120, 112)
			step(riverInteriorInput{mx: int(x), my: int(y), press: true})
			step(riverInteriorInput{mx: int(x), my: int(y), release: true})
			g.previewInteriorAction(interiorPlaceButton)
			step(riverInteriorInput{right: true})
			if !step(riverInteriorInput{use: true}) || s.InteriorPlacements()[1].ID != id {
				t.Fatal("move changed placement identity")
			}
			g.previewInteriorAction(interiorReclaimButton)
			step(riverInteriorInput{right: true})
			if !step(riverInteriorInput{use: true}) || s.InteriorStock("interior.chair") != 1 || len(s.InteriorPlacements()) != 1 {
				t.Fatal("reclaim")
			}
			items := s.InteriorPlacements()
			step(riverInteriorInput{build: true})
			if !step(riverInteriorInput{act: true}) || s.InInterior() || s.Minutes != before || !reflect.DeepEqual(items, s.InteriorPlacements()) {
				t.Fatal("door exit advanced clock/lost décor")
			}
		})
	}
}

func TestInteriorClockAndMissingArtFailClosed(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	s.Player = s.Objects[0].Door().Center()
	g.dir = r.At(-1, 0)
	minute := s.Minutes
	g.interiorArtError = errors.New("missing test atlas")
	if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil || s.InInterior() || s.Minutes != minute {
		t.Fatal("missing art accidentally slept or entered", err)
	}
	g.interiorArtError = nil
	g.interiorArtReady = true
	s.Economy.Bag[r.EggItem] = 1
	if !s.Ship(r.EggItem, 1) {
		t.Fatal("shipping fixture")
	}
	s.Advance(r.Day - 1)
	g.frame = 119
	if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil || !s.InInterior() {
		t.Fatal("door entry", err)
	}
	before, coins := s.Minutes, s.Coins
	g.stepInterior(riverInteriorInput{focused: true, build: true})
	for range 3 {
		g.stepInterior(riverInteriorInput{focused: true})
	}
	if s.Minutes != before || s.Coins != coins || s.ShipQty(r.EggItem) != 1 {
		t.Fatal("build advanced clock")
	}
	g.stepInterior(riverInteriorInput{focused: true, build: true})
	if s.Minutes != before {
		t.Fatal("build dismissal tick")
	}
	g.stepInterior(riverInteriorInput{focused: true})
	if s.Minutes != before+1 || s.Coins != coins+5 || s.ShipQty(r.EggItem) != 0 {
		t.Fatal("ordinary inside minute did not settle dawn once")
	}
	g.stepInterior(riverInteriorInput{focused: true})
	if s.Coins != coins+5 {
		t.Fatal("duplicate dawn payout")
	}
}
