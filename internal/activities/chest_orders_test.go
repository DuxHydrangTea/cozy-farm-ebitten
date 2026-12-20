package activities

import (
	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/quests"
	w "cozyfarm.local/golang/internal/world"
	"testing"
)

func TestChestQuoteCapturesJointRiskAndRejectsChangedCommitment(t *testing.T) {
	g := f.New()
	g.Day = 2
	g.Player = w.ChestPos
	g.Inv[f.Wheat] = 5
	q := ChestQuote(&g, f.Wheat, 1, true)
	if q.Status != Ready || q.Impact.Risky() {
		t.Fatal(q)
	}
	g.Quests[0][0] = quests.Record{Status: quests.Active, Item: f.Wheat, Qty: 2, Reward: 20, OfferDay: 1, Deadline: 2}
	before := g
	if ChestApply(&g, q) || before != g {
		t.Fatal("stale order silently changed bag")
	}
	q = ChestQuote(&g, f.Wheat, 1, true)
	if !q.Impact.Risky() || q.Impact.JointLost != 1 || q.Impact.NPCLost != 0 || q.Impact.CourierLost {
		t.Fatal(q)
	}
	if !ChestApply(&g, q) || g.Inv[f.Wheat] != 4 || g.Stash[f.Wheat] != 1 {
		t.Fatal("new terms rejected")
	}
	q = ChestQuote(&g, f.Wheat, 1, false)
	if q.Impact.Risky() || !ChestApply(&g, q) {
		t.Fatal("withdrawal")
	}
	q = ChestQuote(&g, f.Wheat, 5, true)
	if !q.Impact.CourierLost || q.Impact.NPCLost != 1 || q.Impact.JointLost != 0 {
		t.Fatal(q)
	}
}
