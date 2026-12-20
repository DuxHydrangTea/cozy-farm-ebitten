package activities

import (
	f "cozyfarm.local/golang/internal/farm"
	w "cozyfarm.local/golang/internal/world"
)

type RehomeStatus int

const (
	RehomeInvalid RehomeStatus = iota
	RehomeRemote
	RehomeReadyProduct
	RehomePaidFeed
	RehomePartialProduct
	RehomeEligible
	RehomeStale
	RehomeDone
)

type RehomeToken struct {
	armed         bool
	slot, species int
	revision      uint64
	original      f.Animal
}

func RehomeRoster(g *f.State, b int) []int {
	if g == nil || b < f.Chicken || b > f.Bee {
		return nil
	}
	var slots []int
	for i, a := range g.Animals {
		if a.Kind == b {
			slots = append(slots, i)
		}
	}
	return slots
}
func RehomeUnlocked(g *f.State, b int) bool {
	return g != nil && b >= f.Chicken && b <= f.Bee && g.Level >= unlock[b]
}
func RehomeAtPen(g *f.State, b int) bool {
	return g != nil && g.Area == f.Farm && b >= f.Chicken && b <= f.Bee && w.Dist2(g.Player, w.PenPos(b)) <= 90*90
}
func RehomeDecision(g *f.State, b, slot int) RehomeStatus {
	if !RehomeUnlocked(g, b) || slot < 0 || slot >= len(g.Animals) || g.Animals[slot].Kind != b {
		return RehomeInvalid
	}
	a := g.Animals[slot]
	switch {
	case a.Progress >= 1:
		return RehomeReadyProduct
	case a.Feed > 0 || a.Progress > .999:
		return RehomePaidFeed
	case a.Feed != 0 || a.Progress != 0:
		return RehomePartialProduct
	case !RehomeAtPen(g, b):
		return RehomeRemote
	default:
		return RehomeEligible
	}
}
func RehomePreview(g *f.State, b, slot int) (RehomeToken, RehomeStatus) {
	s := RehomeDecision(g, b, slot)
	if s != RehomeEligible {
		return RehomeToken{}, s
	}
	return RehomeToken{true, slot, b, g.RosterRevision, g.Animals[slot]}, s
}
func (t RehomeToken) Armed() bool { return t.armed }
func RehomeReview(g *f.State, t RehomeToken) RehomeStatus {
	if !t.armed {
		return RehomeInvalid
	}
	if g == nil || t.slot < 0 || t.slot >= len(g.Animals) || g.RosterRevision != t.revision || g.Animals[t.slot].Kind != t.species {
		return RehomeStale
	}
	if s := RehomeDecision(g, t.species, t.slot); s != RehomeEligible {
		return s
	}
	if g.Animals[t.slot] != t.original {
		return RehomeStale
	}
	return RehomeEligible
}

// RehomeConfirm consumes consent even on refusal. It never removes a fed,
// ready or no-longer-visible animal and creates no refund or product.
func RehomeConfirm(g *f.State, t *RehomeToken) RehomeStatus {
	if t == nil || !t.armed {
		return RehomeInvalid
	}
	consent := *t
	*t = RehomeToken{}
	s := RehomeReview(g, consent)
	if s != RehomeEligible {
		return s
	}
	g.Animals[consent.slot] = f.Animal{}
	g.RosterRevision++
	return RehomeDone
}
func NextRehomeSpecies(g *f.State, b, delta int) int {
	if delta == 0 {
		return b
	}
	d := 1
	if delta < 0 {
		d = -1
	}
	i := max(0, min(4, b-1))
	for k := 0; k < 5; k++ {
		i = (i + 5 + d) % 5
		if RehomeUnlocked(g, i+1) {
			return i + 1
		}
	}
	return b
}
func NextIdle(g *f.State, b, focus int, slots []int) int {
	if len(slots) == 0 {
		return -1
	}
	focus = max(0, min(focus, len(slots)-1))
	for n := 1; n <= len(slots); n++ {
		i := (focus + n) % len(slots)
		if RehomeDecision(g, b, slots[i]) == RehomeEligible {
			return i
		}
	}
	return -1
}
