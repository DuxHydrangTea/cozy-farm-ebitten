package planner

import (
	"cozyfarm.local/golang/internal/activities"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

type PickupStatus uint8

const (
	PickupUnavailable PickupStatus = iota
	PickupRemote
	PickupBlocked
	PickupNothing
	PickupReady
	PickupReviewed
	PickupStale
	PickupDone
)

// PickupContext is supplied by the live modal. FromChest means Field Prep
// was opened from the actual farmhouse Chest, not Calendar/Seeds even at
// the same world position. Increment ProfileRevision if the profile reloads
// or switches, and clear the review on modal transitions or focus loss.
type PickupContext struct {
	FromChest, ChestBusy bool
	ProfileRevision      uint64
}

type Pickup struct {
	Status       PickupStatus
	Phase        Phase
	Amounts      [farm.NumItems]int
	Total, Kinds int
	bag, chest   [farm.NumItems]int
	day, level   int
	player       farm.Vec
	profile      uint64
	prep         Prep
}

func PickupQuote(s *farm.State, p Prep, c PickupContext) Pickup {
	if !valid(s) || !p.Kept() || !c.FromChest || c.ChestBusy {
		return Pickup{}
	}
	if !world.ChestNear(world.Area(s.Area), s.Player) {
		return Pickup{Status: PickupRemote}
	}
	v := p.View(s)
	if v.Phase != Today {
		return Pickup{Phase: v.Phase}
	}
	if v.Blocked {
		return Pickup{Status: PickupBlocked, Phase: v.Phase}
	}
	q := Pickup{Phase: Today}
	line := func(item, want int) bool {
		if item <= 0 || item >= farm.NumItems || want < 0 ||
			s.Inv[item] < 0 || s.Inv[item] > farm.InventoryLimit ||
			s.Stash[item] < 0 || s.Stash[item] > farm.InventoryLimit {
			return false
		}
		q.bag[item], q.chest[item] = s.Inv[item], s.Stash[item]
		if want == 0 {
			return true
		}
		t := activities.ChestQuote(s, item, want, false)
		if q.Amounts[item] != 0 || t.Status != activities.Ready || t.Amount != want {
			return false
		}
		q.Amounts[item] = want
		q.Total += want
		q.Kinds++
		return true
	}
	for crop := 1; crop < CropCount; crop++ {
		if v.Rows[crop].Left > 0 && !line(farm.Rule(crop).Seed, v.Rows[crop].Fetch) {
			return Pickup{Status: PickupBlocked, Phase: Today}
		}
	}
	if v.Fertilizer > 0 && !line(farm.Fertilizer, v.FertFetch) {
		return Pickup{Status: PickupBlocked, Phase: Today}
	}
	if q.Total == 0 {
		return Pickup{Status: PickupNothing, Phase: Today}
	}
	q.Status, q.day, q.level, q.player, q.profile, q.prep = PickupReady, s.Day, s.Level, s.Player, c.ProfileRevision, p
	return q
}

// PickupReview stores one quoted plan and commits only on a fresh confirm
// after a later neutral input frame. Beginning again never updates an armed
// quote; if it gets stale, cancel/reopen review and show what is now possible.
type PickupReview struct {
	q        Pickup
	released bool
}

func (r PickupReview) Quote() Pickup { return r.q }

func (r *PickupReview) Clear() {
	if r != nil {
		*r = PickupReview{}
	}
}

func (r *PickupReview) ObserveNeutral() {
	if r != nil && r.q.Status == PickupReady {
		r.released = true
	}
}

func (r *PickupReview) Begin(s *farm.State, p Prep, c PickupContext) PickupStatus {
	if r == nil {
		return PickupUnavailable
	}
	if r.q.Status == PickupReady {
		return PickupReviewed
	}
	q := PickupQuote(s, p, c)
	if q.Status != PickupReady {
		return q.Status
	}
	*r = PickupReview{q: q}
	return PickupReviewed
}

func (r *PickupReview) Confirm(s *farm.State, p Prep, c PickupContext) PickupStatus {
	if r == nil || r.q.Status != PickupReady {
		return PickupUnavailable
	}
	q := r.q
	if PickupQuote(s, p, c) != q {
		r.Clear()
		return PickupStale
	}
	if !r.released {
		return PickupReviewed
	}
	r.Clear()
	next := *s
	for item, want := range q.Amounts {
		if want <= 0 {
			continue
		}
		t := activities.ChestQuote(&next, item, want, false)
		if t.Status != activities.Ready || t.Amount != want || !activities.ChestApply(&next, t) {
			return PickupStale
		}
	}
	// Only these two arrays belong to this action. It does not plant,
	// purchase, mark a checklist, advance time, or write progress.
	s.Inv, s.Stash = next.Inv, next.Stash
	return PickupDone
}
