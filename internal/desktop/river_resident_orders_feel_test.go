package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func residentFeelReady(t *testing.T) *riverGame {
	t.Helper()
	g := farmCheckGame()
	matched, err := g.prepareResidentOrdersQA("resident-orders-ready")
	if !matched || err != nil {
		t.Fatal("ready board", err)
	}
	return g
}
func residentFeelButton(t *testing.T, g *riverGame, id int) farmButton {
	t.Helper()
	for _, b := range g.residentBoardButtons() {
		if b.id == id {
			return b
		}
	}
	t.Fatalf("missing button %d", id)
	return farmButton{}
}
func TestResidentFeelRealInputNoFakeSuccess(t *testing.T) {
	g := residentFeelReady(t)
	s := g.s
	p := &g.residentOrders
	o, _ := g.residentSelected()
	coins, minute := s.Coins, s.Minutes
	b := residentFeelButton(t, g, roDeliver)
	x, y := b.b.x+b.b.w/2, b.b.y+b.b.h/2
	g.residentBoardPointer(x, y, true, false)
	if p.feel.pressedOffset(roDeliver, p.pressed, b.enabled) != 2 || p.review != nil || p.feel.deliveryOffer != "" {
		t.Fatal("held pointer must depress only")
	}
	// Move off and release. Hit boxes never move with the animation.
	g.residentBoardPointer(0, 0, false, false)
	if p.feel.pressedOffset(roDeliver, p.pressed, true) != 0 {
		t.Fatal("drag off still looks armed")
	}
	g.residentBoardPointer(0, 0, false, true)
	if p.review != nil || p.pressed != 0 || s.Coins != coins {
		t.Fatal("drag off confirmed")
	}
	g.residentBoardPointer(x, y, true, false)
	g.residentBoardPointer(x, y, false, true)
	if p.review == nil || p.feel.deliveryOffer != "" || p.focus != roCancel {
		t.Fatal("preview must not celebrate")
	}
	g.residentBoardActivate(p.focus)
	if p.review != nil || p.feel.deliveryOffer != "" || s.Coins != coins || s.Economy.TransactionSeq != 0 {
		t.Fatal("cancel triggered success")
	}
	// An expired actual B0 ticket never produces an animation.
	g.residentBoardActivate(roDeliver)
	if p.review == nil {
		t.Fatal("second preview")
	}
	s.Economy.Bag[o.Needs[0].Item]++
	g.residentBoardActivate(roConfirm)
	if p.review != nil || p.feel.deliveryOffer != "" || p.feel.lastSequence != 0 || s.Coins != coins || !strings.Contains(p.message, "Phiếu đã thay đổi") {
		t.Fatal("stale review celebrated")
	}
	// Commit once through real mouse input; rapid repeats do not restart the effect.
	g.residentBoardActivate(roDeliver)
	b = residentFeelButton(t, g, roConfirm)
	x, y = b.b.x+b.b.w/2, b.b.y+b.b.h/2
	g.residentBoardPointer(x, y, true, false)
	g.residentBoardPointer(x, y, false, true)
	if p.feel.deliveryOffer != o.ID || p.feel.deliveryCoins != o.RewardCoins || p.feel.lastSequence != 1 || p.feel.deliveryAge != 0 || s.Coins != coins+o.RewardCoins || !s.ResidentOffers()[0].Fulfilled {
		t.Fatal("actual commit did not trigger exact feedback", p.feel)
	}
	for range 3 {
		p.feel.advance()
	}
	before := p.feel.deliveryAge
	for range 10 {
		g.residentBoardActivate(roConfirm)
		g.residentBoardActivate(roDeliver)
		g.residentBoardPointer(x, y, false, true)
	}
	if p.feel.deliveryAge != before || p.feel.lastSequence != 1 || s.Economy.TransactionSeq != 1 || s.Coins != coins+o.RewardCoins || s.Minutes != minute {
		t.Fatal("repeat input replayed/advanced game or animation")
	}
	for range residentDeliveryTicks {
		p.feel.advance()
	}
	if p.feel.deliveryOffer != "" || p.feel.lastSequence != 1 || s.Coins != coins+o.RewardCoins || s.Minutes != minute {
		t.Fatal("effect did not expire or changed balance")
	}
}
func TestResidentFeelFullBagAndSaveReload(t *testing.T) {
	g := residentFeelReady(t)
	s := g.s
	o, _ := g.residentSelected()
	p := &g.residentOrders
	// Synthetic existing-item reward, not a new production offer or asset.
	s.Economy.ResidentOrders.Book.Offers[0].RewardItem = &r.LocalOrderLine{Item: r.CheeseItem, Quantity: 1}
	s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: (r.BagSlots - len(o.Needs)) * r.StackLimit}
	for _, n := range o.Needs {
		s.Economy.Bag[n.Item] = n.Quantity + 1
	}
	b := residentFeelButton(t, g, roDeliver)
	if b.enabled {
		t.Fatal("full bag reward not disabled")
	}
	coins := s.Coins
	g.residentBoardPointer(b.b.x+2, b.b.y+2, true, false)
	g.residentBoardPointer(b.b.x+2, b.b.y+2, false, true)
	g.residentBoardActivate(roDeliver)
	if p.review != nil || p.feel.deliveryOffer != "" || p.feel.pressedOffset(roDeliver, p.pressed, b.enabled) != 0 || s.Coins != coins || s.Economy.TransactionSeq != 0 {
		t.Fatal("full bag must not commit or celebrate")
	}
	first := o.Needs[0]
	s.Economy.Bag[first.Item] = first.Quantity // release one input slot during actual commit
	g.residentBoardActivate(roDeliver)
	g.residentBoardActivate(roConfirm)
	if p.feel.deliveryOffer != o.ID || s.BagQty(r.CheeseItem) != 1 || s.Economy.TransactionSeq != 1 {
		t.Fatal("real capacity-freeing reward didn't commit")
	}
	path := filepath.Join(t.TempDir(), "resident-feel.json")
	if err := save.SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("deliveryAge")) || bytes.Contains(raw, []byte("lastSequence")) {
		t.Fatal("transient effect leaked into save", err)
	}
	loaded, err := save.OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	next := farmCheckGame()
	next.s = loaded
	next.openResidentOrders()
	if !loaded.ResidentOffers()[0].Fulfilled || next.residentOrders.feel.deliveryOffer != "" || next.residentOrders.feel.lastSequence != 0 || loaded.Coins != coins+o.RewardCoins || loaded.BagQty(r.CheeseItem) != 1 {
		t.Fatal("save/reopen replayed animation or lost delivery")
	}
	next.residentBoardActivate(roDeliver)
	if next.residentOrders.review != nil || next.residentOrders.feel.deliveryOffer != "" || loaded.Economy.TransactionSeq != 1 {
		t.Fatal("completed reload replayed delivery")
	}
	g.residentOrderBack()
	g.openResidentOrders()
	if g.residentOrders.feel.deliveryOffer != "" || g.residentOrders.feel.lastSequence != 0 {
		t.Fatal("close/reopen replayed success")
	}
}
func TestResidentFeelEventGuardAndFixedPresentation(t *testing.T) {
	f := newResidentOrderFeel()
	if f.scrim().A >= 178 {
		t.Fatal("opening must ease scrim")
	}
	for range residentOpenTicks {
		f.advance()
	}
	if f.scrim().A != 178 {
		t.Fatal("scrim didn't settle")
	}
	e := r.EconomyEvent{Sequence: 7, Transaction: r.EconomyTransaction{EventKind: r.EventOrderFulfilled, SourceID: "resident-order/test/1", CoinDelta: 15}}
	f.deliver("other", e)
	if f.deliveryOffer != "" {
		t.Fatal("foreign event")
	}
	bad := e
	bad.Transaction.EventKind = r.EventItemSold
	f.deliver(e.Transaction.SourceID, bad)
	if f.deliveryOffer != "" {
		t.Fatal("unrelated event")
	}
	f.deliver(e.Transaction.SourceID, e)
	f.advance()
	prior := f
	f.deliver(e.Transaction.SourceID, e)
	if f != prior {
		t.Fatal("duplicate callback reset")
	}
	f.settle()
	if f.deliveryOffer != "" || f.lastSequence != 7 || f.walletPulse() {
		t.Fatal("focus loss should clear visuals but keep guard")
	}
	f.deliver(e.Transaction.SourceID, e)
	if f.deliveryOffer != "" {
		t.Fatal("replayed after interruption")
	}
	// New real sequence may begin immediately, including during another effect.
	e.Sequence = 8
	e.Transaction.CoinDelta = 3
	f.deliver(e.Transaction.SourceID, e)
	if f.lastSequence != 8 || f.deliveryCoins != 3 {
		t.Fatal("new successful event ignored")
	}
	g := residentFeelReady(t)
	before := g.residentBoardButtons()
	p := &g.residentOrders
	for _, b := range before {
		p.feel.tap(b.id)
		p.feel.focus(b.id)
		for range residentTapTicks {
			p.feel.advance()
			if !reflect.DeepEqual(g.residentBoardButtons(), before) {
				t.Fatal("animation moved or disabled targets")
			}
		}
	}
}
func TestResidentFeelCoinAndCheckGeometry(t *testing.T) {
	occupied := []box{residentDetailsArea, residentStatusArea, residentPagePrevBox, residentPageNextBox, {1019, 96, 93, 36}, {164, 164, 942, 24}, {720, 110, 275, 25}, {553, 545, 160, 45}, {728, 545, 176, 45}, {919, 545, 177, 45}, {164, 600, 940, 24}}
	for age := 0; age < residentDeliveryTicks; age++ {
		for _, delay := range []int{0, 4, 8} {
			x, y, ok := residentCoinPoint(age, delay)
			if !ok {
				continue
			}
			if x-5 < 137 || x+5 > 1143 || y-5 < 77 || y+5 > 637 {
				t.Fatal("coin left panel", age, x, y)
			}
			for _, b := range occupied {
				if x+5 > float64(b.x) && x-5 < float64(b.x+b.w) && y+5 > float64(b.y) && y-5 < float64(b.y+b.h) {
					t.Fatal("coin occludes text/target", age, x, y, b)
				}
			}
		}
	}
	f := residentOrderFeel{deliveryOffer: "a", deliveryCoins: 3}
	for i := 0; i < residentDeliveryTicks; i++ {
		scale := f.checkScale("a")
		if scale < 1 || scale > 1.22 || f.checkScale("b") != 1 {
			t.Fatal("bad check scale", scale)
		}
		if (i >= residentCoinFlightTicks) != f.walletPulse() {
			t.Fatal("wallet pulse phase", i)
		}
		f.advance()
	}
}
func TestResidentFeelNativeScenes(t *testing.T) {
	for _, scene := range []string{"resident-orders-polish-press", "resident-orders-polish-early", "resident-orders-polish-mid", "resident-orders-polish-wallet"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			ok, err := g.prepareResidentOrdersQA(scene)
			if !ok || err != nil {
				t.Fatal(ok, err)
			}
			p := g.residentOrders
			if scene == "resident-orders-polish-press" {
				if p.pressed != roConfirm || p.feel.deliveryOffer != "" || g.s.Economy.TransactionSeq != 0 {
					t.Fatal("press scene fake commit")
				}
			} else if p.feel.deliveryOffer == "" || g.s.Economy.TransactionSeq != 1 {
				t.Fatal("success scene missing real commit")
			}
			if scene == "resident-orders-polish-wallet" && !p.feel.walletPulse() {
				t.Fatal("wallet pulse absent")
			}
		})
	}
}

func TestResidentFeelReducedMotionRetainsRealSuccess(t *testing.T) {
	g := residentFeelReady(t)
	g.residentOrderBack()
	g.ui = &Game{reduced: true}
	g.openResidentOrders()
	p := &g.residentOrders
	s := g.s
	o, _ := g.residentSelected()
	coins := s.Coins
	if !p.feel.reduced || p.feel.scrim().A != 178 {
		t.Fatal("existing reduced-motion preference ignored")
	}
	b := residentFeelButton(t, g, roDeliver)
	g.residentBoardPointer(b.b.x+2, b.b.y+2, true, false)
	if p.feel.pressedOffset(roDeliver, p.pressed, true) != 0 {
		t.Fatal("reduced motion moved button")
	}
	g.residentBoardPointer(b.b.x+2, b.b.y+2, false, true)
	g.residentBoardActivate(roConfirm)
	if p.feel.deliveryOffer != "" || p.feel.walletPulse() || p.feel.checkScale(o.ID) != 1 || p.feel.lastSequence != 1 || !s.ResidentOffers()[0].Fulfilled || s.Coins != coins+o.RewardCoins || !strings.Contains(p.message, "Đã giao") {
		t.Fatal("reduced motion hid real success or replayed")
	}
}

// Both deliveries use real B0 confirmation handlers and distinct resident
// offers in one open board. In particular the first animation is still live
// when the second commit arrives, not settled or cleared by reopening.
func TestResidentFeelRapidDistinctDeliveries(t *testing.T) {
	for _, delay := range []int{1, 25, residentDeliveryTicks - 1} {
		t.Run(fmt.Sprintf("after_%d_ticks", delay), func(t *testing.T) {
			g := farmCheckGame()
			s := g.s
			commerceAtCounter(t, g, r.TownBuy)
			g.townTradeBack()
			s.Minutes = 720
			// Use the real current actor position and explicit greeting. No
			// fabricated offer IDs, completion flags, or economy events.
			frame := s.TownLife(0, false)
			for i := 0; i < frame.Count; i++ {
				if frame.Actors[i].ID == "tu" {
					s.Player = frame.Actors[i].Pos
					break
				}
			}
			if id, first := s.GreetResident(0); id != "tu" || !first || !s.ResidentMet("lien") {
				t.Fatalf("could not meet two actual residents: %q", id)
			}
			_, market, err := townQACounter("produce_market")
			if err != nil {
				t.Fatal(err)
			}
			s.Player = market.Center()
			g.openResidentOrders()
			p := &g.residentOrders
			offers := s.ResidentOffers()
			if len(offers) != 2 || offers[0].ID == offers[1].ID || offers[0].ResidentID == offers[1].ResidentID {
				t.Fatalf("need two different real offers: %+v", offers)
			}
			first, second := offers[0], offers[1]
			needs := map[r.FarmItem]int{}
			for _, o := range offers {
				for _, n := range o.Needs {
					needs[n.Item] += n.Quantity
				}
			}
			// Synthetic harvested goods, including one spare per item.
			s.Economy.Bag = map[r.FarmItem]int{}
			for item, qty := range needs {
				s.Economy.Bag[item] = qty + 1
			}
			balance, minute, seq := s.Coins, s.Minutes, s.Economy.TransactionSeq
			g.residentBoardActivate(roDeliver)
			g.residentBoardActivate(roConfirm)
			if !s.ResidentOffers()[0].Fulfilled || s.ResidentOffers()[1].Fulfilled ||
				s.Coins != balance+first.RewardCoins || s.Economy.TransactionSeq != seq+1 ||
				p.feel.deliveryOffer != first.ID || p.feel.deliveryCoins != first.RewardCoins {
				t.Fatal("first transaction and feedback did not commit")
			}
			for range delay {
				p.feel.advance()
			}
			if p.feel.deliveryOffer != first.ID || p.feel.deliveryAge != delay {
				t.Fatal("first effect must still be active")
			}
			g.residentBoardActivate(roCard + 1)
			g.residentBoardActivate(roDeliver)
			if p.review == nil || p.feel.deliveryOffer != first.ID || s.Coins != balance+first.RewardCoins {
				t.Fatal("review blocked by animation or faked second success")
			}
			g.residentBoardActivate(roConfirm)
			after := s.ResidentOffers()
			if len(after) != 2 || after[0].ID != first.ID || !after[0].Fulfilled ||
				after[1].ID != second.ID || !after[1].Fulfilled ||
				s.Coins != balance+first.RewardCoins+second.RewardCoins ||
				s.Economy.TransactionSeq != seq+2 || s.Minutes != minute ||
				p.feel.lastSequence != seq+2 || p.feel.deliveryOffer != second.ID ||
				p.feel.deliveryCoins != second.RewardCoins || p.feel.deliveryAge != 0 ||
				p.feel.checkScale(first.ID) != 1 || p.feel.checkScale(second.ID) <= 1 ||
				!strings.Contains(p.message, fmt.Sprintf("+%d xu", second.RewardCoins)) {
				t.Fatal("second commit must replace transient feedback, preserving first completion and both payments")
			}
			for item := range needs {
				if s.BagQty(item) != 1 {
					t.Fatal("ingredients not consumed exactly once", item, s.BagQty(item))
				}
			}
			for i := range offers {
				g.residentBoardActivate(roCard + i)
				g.residentBoardActivate(roDeliver)
				g.residentBoardActivate(roConfirm)
			}
			if p.review != nil || s.Economy.TransactionSeq != seq+2 ||
				s.Coins != balance+first.RewardCoins+second.RewardCoins ||
				p.feel.deliveryOffer != second.ID || p.feel.deliveryAge != 0 {
				t.Fatal("completed orders could replay payment or animation")
			}
			for range residentDeliveryTicks {
				p.feel.advance()
			}
			if p.feel.deliveryOffer != "" || !s.ResidentOffers()[0].Fulfilled || !s.ResidentOffers()[1].Fulfilled {
				t.Fatal("settling feedback changed persistent completion")
			}
		})
	}
}

// A higher-priority save/exit overlay pauses the board's UI clock. Any
// already-visible success must settle, not resume late after choosing Stay.
func TestResidentFeelInterruptedDeliverySettles(t *testing.T) {
	for _, mode := range []string{"failed_close_save", "ordinary_exit_confirmation", "focus_loss"} {
		for _, age := range []int{1, residentCoinFlightTicks + 4} {
			t.Run(fmt.Sprintf("%s_%d", mode, age), func(t *testing.T) {
				g := residentFeelReady(t)
				s, p := g.s, &g.residentOrders
				o, _ := g.residentSelected()
				g.residentBoardActivate(roDeliver)
				g.residentBoardActivate(roConfirm)
				for range age {
					p.feel.advance()
				}
				if p.feel.deliveryOffer != o.ID || p.feel.deliveryAge != age || !s.ResidentOffers()[0].Fulfilled {
					t.Fatal("need real visible success before interruption")
				}
				bag, offers := maps.Clone(s.Economy.Bag), s.ResidentOffers()
				coin, seq, minute, message := s.Coins, s.Economy.TransactionSeq, s.Minutes, p.message
				writer := func(string, *r.State) error { return errors.New("synthetic failure") }
				switch mode {
				case "failed_close_save":
					g.path = filepath.Join(t.TempDir(), "not-written.json")
					_, closing, err := g.beginRiverSaveFrame(false, true, writer)
					if !closing || err != nil || !g.saveExit.open || g.saveExit.saveBeforeExit {
						t.Fatal("failed save did not open modal", err)
					}
				case "ordinary_exit_confirmation":
					g.saveExit = riverSaveExit{open: true, saveBeforeExit: true}
				case "focus_loss":
					// The production focus-loss branch calls the same helper.
					g.interruptResidentOrderInput()
				}
				if mode != "focus_loss" {
					for range residentDeliveryTicks + 1 {
						if err := g.Update(); err != nil || !g.saveExit.open {
							t.Fatal("overlay not active", err)
						}
					}
					if g.stepRiverSaveExit(riverSaveExitInput{confirm: true}) || g.saveExit.open {
						t.Fatal("Stay must not exit")
					}
				}
				if !p.open || p.selected != o.ID || p.message != message || !s.ResidentOffers()[0].Fulfilled ||
					p.feel.deliveryOffer != "" || p.feel.deliveryCoins != 0 || p.feel.deliveryAge != 0 ||
					p.feel.lastSequence != seq || p.feel.walletPulse() || p.feel.checkScale(o.ID) != 1 ||
					p.feel.scrim().A != 178 || p.feel.focusLeft != 0 || p.feel.tapLeft != 0 {
					t.Fatal("interrupted feedback not settled", p.feel)
				}
				for range residentDeliveryTicks + 1 {
					p.feel.advance()
				}
				g.residentBoardActivate(roDeliver)
				g.residentBoardActivate(roConfirm)
				if p.feel.deliveryOffer != "" || p.feel.lastSequence != seq || s.Coins != coin ||
					s.Economy.TransactionSeq != seq || s.Minutes != minute ||
					!maps.Equal(bag, s.Economy.Bag) || !reflect.DeepEqual(offers, s.ResidentOffers()) {
					t.Fatal("interruption/retry replayed or changed transaction")
				}
			})
		}
	}
}
