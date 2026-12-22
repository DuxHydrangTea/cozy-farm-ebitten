package desktop

import (
	"strings"
	"testing"
)

func TestRiverStallSaleReviewPreviewsAndConfirmsExactAmount(t *testing.T) {
	g := farmCheckGame()
	if err := qaOpenRiverStall(g); err != nil {
		t.Fatal(err)
	}
	s := g.s
	farmClick(t, g, fAct+4)
	if !g.farmPanel.stall.open || g.farmPanel.stall.quantity != 1 || s.Wood != 12 || s.Coins != 50 {
		t.Fatal("opening should be read-only and offer one material")
	}
	g.activateStallReview(stallAll)
	if s.Wood != 12 || s.Coins != 50 || g.farmPanel.stall.quantity != 12 {
		t.Fatal("selecting All should not make a sale")
	}
	g.activateStallReview(stallCancel)
	if g.farmPanel.stall.open || s.Wood != 12 || s.Coins != 50 || !g.farmPanel.open {
		t.Fatal("cancel should keep parent panel and all materials")
	}
	farmClick(t, g, fAct+4)
	g.activateStallReview(stallFive)
	q := s.PlanStallMaterialSale(g.farmPanel.object, g.farmPanel.stall.quantity)
	if !q.Ready || q.Value != 10 || q.Keep != 7 || s.Wood != 12 || s.Coins != 50 {
		t.Fatalf("wrong read-only quantity/remaining quote %+v", q)
	}
	g.activateStallReview(stallConfirm)
	if g.farmPanel.stall.open || s.Wood != 7 || s.Coins != 60 || !strings.Contains(g.farmPanel.message, "Còn 7") {
		t.Fatal("explicit review wasn't applied as quoted")
	}
	g.farmActivate(g.farmPanel.focus)
	if !g.farmPanel.stall.open || g.farmPanel.stall.quantity != 1 || s.Wood != 7 || s.Coins != 60 {
		t.Fatal("repeated parent confirmation should only open a new review")
	}
}

func TestRiverStallSaleDisarmsStaleQuotesAndKeepsOneMaterialRecovery(t *testing.T) {
	g := farmCheckGame()
	if err := qaOpenRiverStall(g); err != nil {
		t.Fatal(err)
	}
	s := g.s
	farmClick(t, g, fAct+4)
	g.activateStallReview(stallFive)
	s.Wood = 8 // Synthetic concurrent model change; old displayed offer must not execute.
	g.activateStallReview(stallConfirm)
	if s.Wood != 8 || s.Coins != 50 || !g.farmPanel.stall.open || g.farmPanel.stall.note == "" {
		t.Fatal("stale amounts must show a fresh quote before spending")
	}
	g.activateStallReview(stallConfirm)
	if s.Wood != 3 || s.Coins != 60 || g.farmPanel.stall.open {
		t.Fatal("updated confirmed quote must sell precisely five")
	}
	s.Wood = 1
	farmClick(t, g, fAct+4)
	if hit := g.stallReviewHit(581, 357); hit != 0 {
		t.Fatal("five should be noninteractive when only one material exists")
	}
	g.navigateStallReview(1, 0)
	if g.farmPanel.stall.focus == stallFive {
		t.Fatal("arrow moved focus onto unavailable preset")
	}
	g.activateStallReview(stallConfirm)
	if g.farmPanel.stall.open || s.Wood != 0 || s.Coins != 62 {
		t.Fatal("old-farm recovery needs to sell exactly one material for two coins")
	}
}
