package pantry

import (
	"cozyfarm.local/golang/internal/activities"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

type WithdrawStatus uint8

const (
	WithdrawUnavailable WithdrawStatus = iota
	WithdrawRemote
	WithdrawLocked
	WithdrawNothing
	WithdrawShort
	WithdrawBagFull
	WithdrawReady
	WithdrawReviewed
	WithdrawStale
	WithdrawDone
)

type WithdrawContext struct {
	InPantry        bool
	ProfileRevision uint64 // Session identity; invalidate even if the next farm has identical stock.
}

type WithdrawPlan struct {
	Status                  WithdrawStatus
	Recipe, Output, Batches int
	Total                   int
	Amounts                 [farm.NumItems]int
	bag, chest              [farm.NumItems]int
	day, level, outBag      int
	player                  farm.Vec
	profile                 uint64
}

// QuoteWithdraw mirrors pantry_withdraw_plan at pinned Odin R25: plan only the
// bag deficits, never count a partial pickup as useful, and fail before even
// looking at ingredients when the future output would exceed its bag stack.
// Amounts and Total are transfer instructions only when Status is Ready.
func QuoteWithdraw(s *farm.State, recipe, batches int, c WithdrawContext) (p WithdrawPlan) {
	r, ok := Standard(recipe)
	if s == nil || !c.InPantry || !ok || batches < 1 || batches > PreviewMax {
		return
	}
	p.Recipe, p.Output, p.Batches = recipe, r.Output, batches
	if !world.ChestNear(world.Area(s.Area), s.Player) {
		p.Status = WithdrawRemote
		return
	}
	if s.Level < r.Level {
		p.Status = WithdrawLocked
		return
	}
	if !stock(s.Inv[r.Output]) {
		return
	}
	if s.Inv[r.Output] > farm.InventoryLimit-batches {
		p.Status = WithdrawBagFull
		return
	}
	p.outBag = s.Inv[r.Output]
	for _, line := range r.Ingredients {
		if line.Item == farm.Hands {
			continue
		}
		if !stock(s.Inv[line.Item]) || !stock(s.Stash[line.Item]) {
			return WithdrawPlan{}
		}
		p.Amounts[line.Item] += line.Count * batches
		p.bag[line.Item], p.chest[line.Item] = s.Inv[line.Item], s.Stash[line.Item]
	}
	for item, want := range p.Amounts {
		if want == 0 {
			continue
		}
		n := max(0, want-s.Inv[item])
		p.Amounts[item] = n
		if n == 0 {
			continue
		}
		p.Total += n
		if s.Stash[item] < n {
			p.Status = WithdrawShort
			return
		}
		q := activities.ChestQuote(s, item, n, false)
		if q.Status != activities.Ready || q.Amount != n {
			p.Status = WithdrawBagFull
			return
		}
	}
	if p.Total == 0 {
		p.Status = WithdrawNothing
	} else {
		p.Status = WithdrawReady
		p.player, p.day, p.level, p.profile = s.Player, s.Day, s.Level, c.ProfileRevision
	}
	return
}

type WithdrawReview struct {
	plan     WithdrawPlan
	released bool
}

func (r WithdrawReview) Quote() WithdrawPlan { return r.plan }
func (r WithdrawReview) Released() bool      { return r.released }

func (r *WithdrawReview) Clear() {
	if r != nil {
		*r = WithdrawReview{}
	}
}

func (r *WithdrawReview) ObserveNeutral() {
	if r != nil && r.plan.Status == WithdrawReady {
		r.released = true
	}
}

func (r *WithdrawReview) Begin(s *farm.State, recipe, batches int, c WithdrawContext) WithdrawStatus {
	if r == nil {
		return WithdrawUnavailable
	}
	if r.plan.Status == WithdrawReady {
		return WithdrawReviewed
	}
	p := QuoteWithdraw(s, recipe, batches, c)
	if p.Status != WithdrawReady {
		return p.Status
	}
	*r = WithdrawReview{plan: p}
	return WithdrawReviewed
}

func (r *WithdrawReview) Confirm(s *farm.State, recipe, batches int, c WithdrawContext) WithdrawStatus {
	if r == nil || r.plan.Status != WithdrawReady {
		return WithdrawUnavailable
	}
	p := r.plan
	if QuoteWithdraw(s, recipe, batches, c) != p {
		r.Clear()
		return WithdrawStale
	}
	if !r.released {
		return WithdrawReviewed
	}
	r.Clear()
	next := *s
	for item, n := range p.Amounts {
		if n == 0 {
			continue
		}
		t := activities.ChestQuote(&next, item, n, false)
		if t.Status != activities.Ready || t.Amount != n || !activities.ChestApply(&next, t) {
			return WithdrawStale
		}
	}
	// No crafting, fees, time change, preference writes, or progress saves.
	s.Inv, s.Stash = next.Inv, next.Stash
	return WithdrawDone
}
