package orders

import (
	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/quests"
	w "cozyfarm.local/golang/internal/world"
	"testing"
)

func TestDailyCalendarAndNeutralPayout(t *testing.T) {
	g := f.New()
	if Quote(&g, false).Status != Unavailable {
		t.Fatal("opens too early")
	}
	for lv := 0; lv <= 4; lv++ {
		for day := 2; day <= 29; day++ {
			g.Day, g.Level = day, lv
			q := Quote(&g, false)
			if q.Item == 0 {
				if q.Status != Unavailable || q.RequiredLevel <= lv {
					t.Fatal(q)
				}
				continue
			}
			if q.Amount != 2+(day+q.Item)%3 || q.Reward != (q.Base*q.Amount*5+3)/4 || q.Status != MissingStock {
				t.Fatal(lv, day, q)
			}
			g.Clock = f.Dusk
			if Quote(&g, false) != q {
				t.Fatal("clock changed request")
			}
		}
	}
	g.Level = 0
	g.Day = 2
	q := Quote(&g, false)
	if q.Item != f.Wheat || q.Amount != 3 || q.Base != 11 || q.Reward != 42 {
		t.Fatal(q)
	}
	g.Day = 14
	q = Quote(&g, false)
	if q.Status != Unavailable || q.RequiredLevel != 3 {
		t.Fatal(q)
	}
}
func TestCourierTransactionBoundariesAndDeliberateMixedPayment(t *testing.T) {
	g := f.New()
	g.Day = 2
	g.Inv[f.Wheat] = 5
	g.Stash[f.Wheat] = 10
	q := Quote(&g, false)
	if q.Status != Ready || Deliver(&g, q) {
		t.Fatal("not on site")
	}
	g.Area = f.Town
	g.Player = w.Stalls[3].Add(w.Vec{X: 130.1})
	if Deliver(&g, q) {
		t.Fatal("outside radius")
	}
	g.Player = w.Stalls[3].Add(w.Vec{X: 130})
	saved := g
	g.Coins = CoinMax - 40
	if Quote(&g, false).Status != PouchFull {
		t.Fatal("cash only must not fit")
	}
	mix := Quote(&g, true)
	if mix.Status != Ready || mix.BagFull || mix.Coins != 32 || mix.Fertilizer != 2 {
		t.Fatal(mix)
	}
	g.Inv[f.Fertilizer] = 998
	before := g
	if Deliver(&g, mix) || Deliver(&g, Quote(&g, true)) || g != before {
		t.Fatal("mixed bag space not checked")
	}
	g = saved
	g.Coins++
	before = g
	if Deliver(&g, q) || g != before {
		t.Fatal("stale quote")
	}
	g.Coins--
	if !Deliver(&g, q) || g.Coins != 66 || g.Inv[f.Wheat] != 2 || g.OrderClaimDay != 2 || g.Stash != saved.Stash || Deliver(&g, q) || Quote(&g, true).Status != Claimed {
		t.Fatal("cash repeat")
	}
	g = saved
	mix = Quote(&g, true)
	if !Deliver(&g, mix) || g.Inv[f.Fertilizer] != 2 || g.Coins != 56 || g.Inv[f.Wheat] != 2 {
		t.Fatal("mixed cash", mix, g.Inv, g.Coins)
	}
}
func TestExactChestRisksIncludeJointOnly(t *testing.T) {
	g := f.New()
	g.Day = 2
	g.Inv[f.Wheat] = 5
	g.Quests[0][0] = quests.Record{Status: quests.Active, Item: f.Wheat, Qty: 2, Reward: 20, OfferDay: 1, Deadline: 2}
	g.Stash[f.Wheat] = 100
	untouched := g
	v := CoFit(&g)
	if !v.CourierStock || v.NPCReady != 1 || v.NPCWithCourier != 1 {
		t.Fatal(v)
	}
	a := DepositImpact(&g, f.Wheat, 1)
	if a.JointLost != 1 || a.NPCLost != 0 || a.CourierLost {
		t.Fatal("joint only", a)
	}
	a = DepositImpact(&g, f.Wheat, 3)
	if !a.CourierLost || a.NPCLost != 0 || a.JointLost != 0 {
		t.Fatal("courier precedence", a)
	}
	a = DepositImpact(&g, f.Wheat, 4)
	if !a.CourierLost || a.NPCLost != 1 || a.JointLost != 0 {
		t.Fatal("dual risk", a)
	}
	if g != untouched || DepositImpact(&g, f.Egg, 1).Risky() {
		t.Fatal("unrelated effect")
	}
	g.Coins = CoinMax - 30
	if q := CoFit(&g); q.NPCWithCourier != 0 || q.CoinGap != 32 || q.NPCReady != 1 {
		t.Fatal("pouch", q)
	}
}
func TestCoFitSelectsMaxCountNotFirstDueRecord(t *testing.T) {
	g := f.New()
	g.Day = 5
	g.Inv[f.Wheat] = 3
	g.Inv[f.Egg] = 1
	due := func(item, n int) quests.Record {
		return quests.Record{Status: quests.Active, OfferDay: 4, Deadline: 5, Item: item, Qty: n, Reward: n * 10}
	}
	g.Quests[0][0] = due(f.Wheat, 3)
	g.Quests[0][1] = due(f.Wheat, 1)
	g.Quests[1][0] = due(f.Wheat, 2)
	g.Quests[1][1] = due(f.Egg, 1)
	if q := CoFit(&g); q.NPCReady != 3 {
		t.Fatal(q)
	}
	if q := DepositImpact(&g, f.Wheat, 1); q.NPCLost != 1 || q.CourierLost {
		t.Fatal(q)
	}
}
