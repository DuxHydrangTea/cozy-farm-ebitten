package activities

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

type PairStatus int

const (
	PairNotChosen PairStatus = iota
	PairRemote
	PairLocked
	PairInvalidCount
	PairShort
	PairNoRoom
	PairReady
	PairReviewed
	PairStale
	PairDone
)
const PairMax = 5

// Pair is a read-only snapshot restricted to the two named recipes' touched stocks.
// Clock and unrelated stocks intentionally do not invalidate the reviewed terms.
type Pair struct {
	Status                               PairStatus
	Outputs, Counts, Recipes             [2]int
	Needs, Produces, Shortages, Overflow [farm.NumItems]int
	before                               [farm.NumItems]int
	level, day                           int
	at                                   farm.Vec
}

func PairedQuote(g *farm.State, first, second, x, y int) (q Pair) {
	if g == nil || first == second {
		return
	}
	r, ok := trade.StandardRecipe(first)
	if !ok {
		return
	}
	s, ok := trade.StandardRecipe(second)
	if !ok {
		return
	}
	if g.Area != farm.Farm || world.Dist2(g.Player, world.ProcessPos) > 85*85 {
		q.Status = PairRemote
		return
	}
	if x < 1 || y < 1 || x > PairMax || y > PairMax {
		q.Status = PairInvalidCount
		return
	}
	q.Recipes = [2]int{first, second}
	q.Counts = [2]int{x, y}
	for i, spec := range [2]trade.RecipeSpec{r, s} {
		if g.Level < spec.Level {
			return Pair{Status: PairLocked}
		}
		if spec.Output <= 0 || spec.Output >= farm.NumItems || q.Produces[spec.Output] != 0 {
			return Pair{}
		}
		q.Outputs[i] = spec.Output
		q.Produces[spec.Output] = q.Counts[i]
		for item, n := range spec.Inputs {
			q.Needs[item] += n * q.Counts[i]
		}
	}
	short, full := false, false
	for item, have := range g.Inv {
		use, add := q.Needs[item], q.Produces[item]
		if use == 0 && add == 0 {
			continue
		}
		if have < 0 || have > farm.InventoryLimit {
			return Pair{}
		}
		q.before[item] = have
		q.Shortages[item] = max(0, use-have)
		q.Overflow[item] = max(0, max(0, have-use)+add-farm.InventoryLimit)
		short = short || q.Shortages[item] > 0
		full = full || q.Overflow[item] > 0
	}
	q.day, q.level, q.at = g.Day, g.Level, g.Player
	switch {
	case short:
		q.Status = PairShort
	case full:
		q.Status = PairNoRoom
	default:
		q.Status = PairReady
	}
	return
}

// PairReview is transient: create one per panel, discard on close, profile
// change, focus/size/input discontinuity. Accept requires a release between
// the two deliberate actions and rechecks the recipes and stocks.
type PairReview struct {
	quote       Pair
	waitRelease bool
}

func (r *PairReview) Begin(g *farm.State, first, second, x, y int) PairStatus {
	if r == nil {
		return PairNotChosen
	}
	if r.quote.Status == PairReady {
		return PairReviewed
	}
	q := PairedQuote(g, first, second, x, y)
	if q.Status != PairReady {
		return q.Status
	}
	r.quote = q
	r.waitRelease = true
	return PairReviewed
}
func (r *PairReview) Release() {
	if r != nil {
		r.waitRelease = false
	}
}
func (r *PairReview) Cancel() {
	if r != nil {
		*r = PairReview{}
	}
}
func (r *PairReview) Confirm(g *farm.State, first, second, x, y int) PairStatus {
	if r == nil || r.quote.Status != PairReady {
		return PairNotChosen
	}
	q := r.quote
	if PairedQuote(g, first, second, x, y) != q {
		r.Cancel()
		return PairStale
	}
	if r.waitRelease {
		return PairReviewed
	}
	r.Cancel()
	next := g.Inv
	for i, v := range next {
		next[i] = v - q.Needs[i] + q.Produces[i]
	}
	g.Inv = next
	return PairDone
}
