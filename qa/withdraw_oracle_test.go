package qa_test

import (
	"bytes"
	f "cozyfarm.local/golang/internal/farm"
	p "cozyfarm.local/golang/internal/pantry"
	w "cozyfarm.local/golang/internal/world"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestR25PantryWithdrawalsAgainstOdin(t *testing.T) {
	raw, e := os.ReadFile("testdata/withdraw_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 410 {
		t.Fatal("truncated source cases", len(lines))
	}
	row, done, blocked, rereview, rawCases := 0, 0, 0, 0, 0
	for _, line := range lines {
		row++
		v := strings.Fields(line)
		nAt := func(i int) int {
			n, e := strconv.Atoi(v[i])
			if e != nil {
				t.Fatal("unreadable reference", row, v[i])
			}
			return n
		}
		idx, n := nAt(1), nAt(2)
		baseFarm := f.New()
		ctx := p.WithdrawContext{InPantry: true, ProfileRevision: 7}
		if v[0] == "raw" {
			rawCases++
			ctx.InPantry = nAt(3) == 1
			baseFarm.Level = 4
			baseFarm.Player = w.ChestPos
			old := baseFarm
			q := p.QuoteWithdraw(&baseFarm, idx, n, ctx)
			if baseFarm != old || int(q.Status) != nAt(4) || q.Output != nAt(5) || q.Total != nAt(6) {
				t.Fatal("raw input mismatch", row, idx, n, q, line)
			}
			continue
		}
		if v[0] != "move" || len(v) != 16+f.NumItems {
			t.Fatal(row, "bad transfer fixture", len(v))
		}
		g := baseFarm
		g.Level, g.Day, g.Coins = 4, 4, 37
		g.Area = f.Farm
		g.Player = w.ChestPos
		g.Player.X += 95
		rec, valid := p.Standard(idx)
		if !valid {
			t.Fatal("missing recipe", idx)
		}
		first, last := rec.Ingredients[0], rec.Ingredients[0]
		for _, a := range rec.Ingredients {
			if a.Item != f.Hands {
				last = a
			}
		}
		for j := 0; j < f.NumItems; j++ {
			g.Inv[j] = 0
			if j != f.Hands {
				g.Stash[j] = 800
			}
		}
		fix := nAt(3)
		switch fix {
		case 1:
			for _, a := range rec.Ingredients {
				if a.Item != f.Hands {
					g.Inv[a.Item] = a.Count * n
				}
			}
		case 2:
			g.Stash[first.Item] = first.Count*n - 1
		case 3:
			g.Stash[last.Item] = last.Count*n - 1
		case 4:
			g.Player.X += .25
		case 5:
			g.Area = f.Town
		case 6:
			g.Level = max(0, rec.Level-1)
		case 7:
			g.Inv[rec.Output] = f.InventoryLimit - n + 1
		case 8:
			g.Inv[rec.Output] = f.InventoryLimit - n
		case 9:
			for _, a := range rec.Ingredients {
				if a.Item != f.Hands {
					g.Inv[a.Item] = a.Count * n / 2
				}
			}
		}
		initial := g
		ticket := p.QuoteWithdraw(&g, idx, n, ctx)
		var r p.WithdrawReview
		if g != initial || int(ticket.Status) != nAt(4) || ticket.Output != nAt(5) || ticket.Total != nAt(6) {
			t.Fatalf("quote mismatch row=%d Go %+v old=%s", row, ticket, line)
		}
		_ = r.Begin(&g, idx, n, ctx)
		if g != initial || nAt(8) != 0 || (r.Quote().Status == p.WithdrawReady) != (nAt(9) == 1) {
			t.Fatal("first press must only review", row)
		}
		switch fix {
		case 10:
			g.Inv[first.Item] = 1
		case 11:
			g.Player.X += .25
		case 12:
			g.Stash[last.Item] = 0
		case 13:
			g.Inv[rec.Output] = f.InventoryLimit
		case 14:
			g.Coins += 5
		}
		before := g
		actual := p.QuoteWithdraw(&g, idx, n, ctx)
		if g != before || int(actual.Status) != nAt(7) {
			t.Fatal("mutated preview or post-change status", row)
		}
		held := func(old, now [f.NumItems]int) int {
			d := 0
			for i := range old {
				if now[i] > old[i] {
					d += now[i] - old[i]
				}
			}
			return d
		}
		r.ObserveNeutral()
		st := r.Confirm(&g, idx, n, ctx)
		d2 := held(before.Inv, g.Inv)
		if d2 != nAt(10) || (d2 > 0) != (st == p.WithdrawDone) {
			t.Fatal("confirmation changed wrong quantity", row, d2, nAt(10), st)
		}
		// Odin's next press implicitly reviews the changed plan. The Go port intentionally clears
		// a stale ticket and asks for an explicit fresh review; the old input cannot move stock.
		if nAt(11) == 1 {
			if g != before || actual.Status != p.WithdrawReady {
				t.Fatal("stale support mismatch", row)
			}
			if r.Quote().Status != p.WithdrawReady {
				_ = r.Begin(&g, idx, n, ctx)
			}
			if g != before {
				t.Fatal("re-review moved stock", row)
			}
			rereview++
		}
		second := g
		r.ObserveNeutral()
		_ = r.Confirm(&g, idx, n, ctx)
		if d := held(second.Inv, g.Inv); d != nAt(12) {
			t.Fatal("after fresh re-review", row, d, nAt(12))
		}
		if nAt(13) != 0 || r.Quote().Status == p.WithdrawReady {
			t.Fatal("old receipt still armed", row)
		}
		if g.Coins != nAt(14) || g.Inv[rec.Output] != nAt(15) {
			t.Fatal("charged or crafted during transfer", row)
		}
		final := before
		for i := 0; i < f.NumItems; i++ {
			var need, inv, chest int
			if _, e := fmt.Fscanf(bytes.NewBufferString(v[16+i]), "%d:%d:%d", &need, &inv, &chest); e != nil {
				t.Fatal("bad source triple", row, e)
			}
			if ticket.Amounts[i] != need {
				t.Fatalf("source required counts row %d item %d Go %d source %d", row, i, ticket.Amounts[i], need)
			}
			final.Inv[i], final.Stash[i] = inv, chest
		}
		if final != g {
			t.Fatal("non-atomic inventory/chest or unrelated farm change", row, idx, n, fix)
		}
		if nAt(10)+nAt(12) > 0 {
			done++
		} else {
			blocked++
		}
	}
	if done == 0 || blocked == 0 || rereview == 0 || rawCases != 50 {
		t.Fatal("missing real outcomes", done, blocked, rereview, rawCases)
	}
	t.Logf("410 original pantry receipts: 360 multi-press stock routes (completed %d, blocked/no-op %d, changed-plan re-reviews %d), 50 raw/index/panel bounds. All 27 planned/received/removed item stacks and full unrelated farm state checked.", done, blocked, rereview)
}

// Stronger Go safeguards do not claim a direct Odin counterpart. A profile reload
// with identical ingredients must invalidate a review just as a changed recipe does.
func TestGoPantryWithdrawalRequiresSameSessionAndFreshEdge(t *testing.T) {
	type edit func(*f.State, *p.WithdrawContext, *int, *int)
	cases := map[string]edit{
		"profile id":                   func(_ *f.State, c *p.WithdrawContext, _, _ *int) { c.ProfileRevision++ },
		"position even still near":     func(s *f.State, _ *p.WithdrawContext, _, _ *int) { s.Player.X++ },
		"new day":                      func(s *f.State, _ *p.WithdrawContext, _, _ *int) { s.Day++ },
		"new level":                    func(s *f.State, _ *p.WithdrawContext, _, _ *int) { s.Level-- },
		"chest stock still sufficient": func(s *f.State, _ *p.WithdrawContext, _, _ *int) { s.Stash[f.Wheat]++ },
		"output still fits":            func(s *f.State, _ *p.WithdrawContext, _, _ *int) { s.Inv[f.Bread]++ },
		"menu closed":                  func(_ *f.State, c *p.WithdrawContext, _, _ *int) { c.InPantry = false },
		"recipe changed":               func(_ *f.State, _ *p.WithdrawContext, i, _ *int) { *i = 1 },
		"another quantity":             func(_ *f.State, _ *p.WithdrawContext, _, n *int) { *n = 2 },
	}
	for name, fn := range cases {
		t.Run(name, func(t *testing.T) {
			s := f.New()
			s.Level = 4
			s.Player = w.ChestPos
			s.Inv[f.Wheat] = 0
			s.Inv[f.Egg] = 0
			s.Stash[f.Wheat] = 12
			s.Stash[f.Egg] = 5
			c := p.WithdrawContext{InPantry: true, ProfileRevision: 9}
			var r p.WithdrawReview
			i, n := 0, 1
			initial := s
			if r.Begin(&s, i, n, c) != p.WithdrawReviewed || r.Confirm(&s, i, n, c) != p.WithdrawReviewed || s != initial {
				t.Fatal("held edge moved stock")
			}
			r.ObserveNeutral()
			fn(&s, &c, &i, &n)
			before := s
			if r.Confirm(&s, i, n, c) != p.WithdrawStale || s != before || r.Quote().Status == p.WithdrawReady {
				t.Fatal("stale/reloaded review moved stock")
			}
			if r.Confirm(&s, i, n, c) == p.WithdrawDone || s != before {
				t.Fatal("stale ticket replayed")
			}
		})
	}
}
