package river

import "testing"

func TestPenFeedForDawnSharesThreeRationsBetweenStarterPens(t *testing.T) {
	s := New()
	coop, barn := -1, -1
	for i, o := range s.Objects {
		switch o.Kind {
		case Coop:
			coop = i
		case Barn:
			barn = i
		}
	}
	if coop < 0 || barn < 0 {
		t.Fatal("starter pens unavailable")
	}
	s.Economy.Bag[RationItem] = 3
	coins := s.Coins
	if got := s.PlanPenFeed(coop); got != (PenFeedPlan{Trough: 0, Capacity: 6, Bag: 3, ForDawn: 2, ToMax: 3}) {
		t.Fatalf("unexpected two-hen quote: %+v", got)
	}
	if n := s.FeedPenForDawn(coop); n != 2 || s.BagQty(RationItem) != 1 || s.FeedPenForDawn(coop) != 0 {
		t.Fatalf("expected exactly two for coop, preserving barn's ration, got %d", n)
	}
	if n := s.FeedPenForDawn(barn); n != 1 || s.BagQty(RationItem) != 0 {
		t.Fatalf("cow did not get the last ration: %d", n)
	}
	s.Advance(Day - 1)
	if s.Objects[coop].Herd[0].Goods != 0 || s.Objects[barn].Herd[0].Goods != 0 {
		t.Fatal("food paid before 06:00")
	}
	s.Advance(1)
	c, b := s.Objects[coop], s.Objects[barn]
	if c.Feed != 0 || b.Feed != 0 || c.Herd[0].Goods+c.Herd[1].Goods != 2 || b.Herd[0].Goods != 1 || s.Coins != coins || s.ShipmentValue() != 0 {
		t.Fatal("dawn did not create exactly two eggs and one milk with no price/shipping change")
	}
}

func TestPenFeedForDawnLeavesFullAndAlreadyFedAnimalsOut(t *testing.T) {
	s := New()
	coop := -1
	for i, o := range s.Objects {
		if o.Kind == Coop {
			coop = i
			break
		}
	}
	if coop < 0 {
		t.Fatal("no coop")
	}
	o := &s.Objects[coop]
	o.Herd[0].Goods = 3
	o.Feed = 1
	s.Economy.Bag[RationItem] = 7
	if q := s.PlanPenFeed(coop); q.ForDawn != 0 || q.ToMax != 5 {
		t.Fatalf("unexpected fed/full quote: %+v", q)
	}
	if s.FeedPenForDawn(coop) != 0 || o.Feed != 1 || s.BagQty(RationItem) != 7 {
		t.Fatal("already fed or full animals took more")
	}
	o.Feed = 0
	if s.FeedPenForDawn(coop) != 1 || o.Feed != 1 || s.BagQty(RationItem) != 6 {
		t.Fatal("only the eligible hen should get food")
	}
	if s.FeedPen(coop) != 5 || o.Feed != 6 || s.BagQty(RationItem) != 1 {
		t.Fatal("explicit max no longer follows the prior rules")
	}
	if s.PlanPenFeed(-1) != (PenFeedPlan{}) || s.FeedPenForDawn(-1) != 0 {
		t.Fatal("unexpected invalid pen action")
	}
}
