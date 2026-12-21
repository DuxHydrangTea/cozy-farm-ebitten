package pantry

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

func withdrawFixture() farm.State {
	s := farm.New()
	s.Player, s.Level = world.ChestPos, 4
	s.Inv[farm.Wool], s.Inv[farm.Wheat], s.Inv[farm.Honey] = 1, 2, 1
	s.Stash[farm.Wool], s.Stash[farm.Wheat], s.Stash[farm.Honey] = 4, 7, 4
	return s
}

func TestR25WithdrawExactAtomicWithoutCraftOrCoins(t *testing.T) {
	s := withdrawFixture()
	c := WithdrawContext{InPantry: true, ProfileRevision: 1}
	before := s
	q := QuoteWithdraw(&s, 2, 2, c)
	if q.Status != WithdrawReady || q.Output != farm.WoolCake || q.Batches != 2 || q.Total != 4 ||
		q.Amounts[farm.Wool] != 1 || q.Amounts[farm.Wheat] != 2 || q.Amounts[farm.Honey] != 1 || s != before {
		t.Fatalf("invalid pinned Wool Cake plan %#v", q)
	}
	var rev WithdrawReview
	if rev.Begin(&s, 2, 2, c) != WithdrawReviewed || rev.Quote() != q || s != before {
		t.Fatal("review mutated inventory or lost plan")
	}
	if rev.Confirm(&s, 2, 2, c) != WithdrawReviewed || s != before {
		t.Fatal("held review confirmed")
	}
	rev.ObserveNeutral()
	if rev.Confirm(&s, 2, 2, c) != WithdrawDone {
		t.Fatal("released confirm did not execute")
	}
	expected := before
	for item, n := range q.Amounts {
		expected.Inv[item] += n
		expected.Stash[item] -= n
	}
	if s != expected {
		t.Fatalf("unexpected state mutation: bag %v chest %v", s.Inv, s.Stash)
	}
	if rev.Confirm(&s, 2, 2, c) != WithdrawUnavailable || s != expected || QuoteWithdraw(&s, 2, 2, c).Status != WithdrawNothing {
		t.Fatal("pickup repeated or still described as needed")
	}
}

func TestR25WithdrawBlocksAndBoundary(t *testing.T) {
	c := WithdrawContext{InPantry: true}
	for _, v := range []struct {
		name   string
		status WithdrawStatus
		change func(*farm.State)
	}{
		{"inclusive radius", WithdrawReady, func(s *farm.State) { s.Player.X += 95 }},
		{"out of range", WithdrawRemote, func(s *farm.State) { s.Player.X += 95.25 }},
		{"same coordinates in town", WithdrawRemote, func(s *farm.State) { s.Area = farm.Town }},
		{"locked", WithdrawLocked, func(s *farm.State) { s.Level = 3 }},
		{"short last ingredient", WithdrawShort, func(s *farm.State) { s.Stash[farm.Honey] = 0 }},
		{"output full for batch", WithdrawBagFull, func(s *farm.State) { s.Inv[farm.WoolCake] = farm.InventoryLimit - 1 }},
		{"exact output headroom", WithdrawReady, func(s *farm.State) { s.Inv[farm.WoolCake] = farm.InventoryLimit - 2 }},
		{"invalid component stock", WithdrawUnavailable, func(s *farm.State) { s.Inv[farm.Wheat] = -1 }},
	} {
		t.Run(v.name, func(t *testing.T) {
			s := withdrawFixture()
			v.change(&s)
			before := s
			var rev WithdrawReview
			if got := QuoteWithdraw(&s, 2, 2, c); got.Status != v.status || s != before {
				t.Fatalf("%+v", got)
			}
			if v.status != WithdrawReady && (rev.Begin(&s, 2, 2, c) != v.status || rev.Confirm(&s, 2, 2, c) != WithdrawUnavailable || s != before) {
				t.Fatal("blocked state could move items")
			}
		})
	}
	s := withdrawFixture()
	for _, params := range [][2]int{{-1, 1}, {6, 1}, {2, 0}, {2, 100}} {
		if q := QuoteWithdraw(&s, params[0], params[1], c); q.Status != WithdrawUnavailable {
			t.Fatal(params, q)
		}
	}
	if q := QuoteWithdraw(&s, 2, 2, WithdrawContext{}); q.Status != WithdrawUnavailable {
		t.Fatal("non-Pantry context authorized transaction")
	}
}

func TestR25WithdrawFullWitnessRejectsAnyRelevantChange(t *testing.T) {
	for _, v := range []struct {
		name   string
		change func(*farm.State, *int, *int, *WithdrawContext)
	}{
		{"short third line", func(s *farm.State, _ *int, _ *int, _ *WithdrawContext) { s.Stash[farm.Honey] = 0 }},
		{"same deficits changed relevant chest stock", func(s *farm.State, _ *int, _ *int, _ *WithdrawContext) { s.Stash[farm.Honey]++ }},
		{"changed output room still fits", func(s *farm.State, _ *int, _ *int, _ *WithdrawContext) { s.Inv[farm.WoolCake]++ }},
		{"new day", func(s *farm.State, _ *int, _ *int, _ *WithdrawContext) { s.Day++ }},
		{"moved within reach", func(s *farm.State, _ *int, _ *int, _ *WithdrawContext) { s.Player.X++ }},
		{"different recipe", func(_ *farm.State, i *int, _ *int, _ *WithdrawContext) { *i = 1 }},
		{"different batch count", func(_ *farm.State, _ *int, n *int, _ *WithdrawContext) { *n = 3 }},
		{"same stock new profile", func(_ *farm.State, _ *int, _ *int, c *WithdrawContext) { c.ProfileRevision++ }},
		{"left Pantry", func(_ *farm.State, _ *int, _ *int, c *WithdrawContext) { c.InPantry = false }},
	} {
		t.Run(v.name, func(t *testing.T) {
			s := withdrawFixture()
			c := WithdrawContext{InPantry: true, ProfileRevision: 1}
			i, n := 2, 2
			var rev WithdrawReview
			if rev.Begin(&s, i, n, c) != WithdrawReviewed {
				t.Fatal("fixture could not review")
			}
			rev.ObserveNeutral()
			v.change(&s, &i, &n, &c)
			before := s
			if rev.Confirm(&s, i, n, c) != WithdrawStale || s != before || rev.Quote().Status != WithdrawUnavailable {
				t.Fatal("changed review was not rejected atomically")
			}
		})
	}
}
