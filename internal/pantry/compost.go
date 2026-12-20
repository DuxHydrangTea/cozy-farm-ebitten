// Package pantry forecasts the real recipe stock and resources. Forecasts
// never craft or move stock. Compost changes only the exact reviewed bag.
package pantry

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

const CompostMax = 99

type CompostStatus uint8

const (
	CompostInvalid CompostStatus = iota
	CompostCount
	CompostShort
	CompostFull
	CompostReady
)

type IngredientSpec struct{ Item, Count int }

type CompostBlend struct {
	Title      string
	Materials  [2]IngredientSpec
	Fertilizer int
}

var blends = [2]CompostBlend{
	{"Field Mulch", [2]IngredientSpec{{farm.Wheat, 1}, {farm.Berry, 1}}, 2},
	{"Orchard Compost", [2]IngredientSpec{{farm.Melon, 1}, {farm.Pumpkin, 1}}, 4},
}

func Blends() [2]CompostBlend { return blends }

type CompostRequest struct {
	Blend, Dish, Batches int // a nonzero Dish selects that one finished dish instead
}

type CompostLine struct {
	Item, Have, Needed, Short, Remaining int
	Depleted                             bool
}

type CompostTerms struct {
	Request                                         CompostRequest
	Status                                          CompostStatus
	AtWorkshop                                      bool
	Lines                                           [2]CompostLine
	FirstMissing                                    int
	MaxBatches, Out, FertilizerBefore, RoomRequired int
	InputMarket, OutputMarket                       int
	day                                             int
	area                                            int
	pos                                             farm.Vec
}

func NearWorkshop(g *farm.State) bool {
	return g != nil && g.Area == farm.Farm && world.Dist2(g.Player, world.ProcessPos) <= 85*85
}
func (q CompostTerms) CanMake() bool { return q.AtWorkshop && q.Status == CompostReady }

func PreparedYield(item int) int {
	switch item {
	case farm.Bread, farm.Cheese, farm.BerryTart:
		return 2
	case farm.WoolCake, farm.SunflowerCrunch, farm.MoonPreserve:
		return 3
	}
	return 0
}

func QuoteCompost(g *farm.State, r CompostRequest) (q CompostTerms) {
	q.Request = r
	if g == nil || g.Day < 1 || g.Day > farm.LastDay {
		return
	}
	q.AtWorkshop = NearWorkshop(g)
	q.day, q.area, q.pos = g.Day, g.Area, g.Player
	var rule CompostBlend
	limit := CompostMax
	if r.Dish != farm.Hands {
		rule.Materials[0] = IngredientSpec{r.Dish, 1}
		rule.Fertilizer = PreparedYield(r.Dish)
		limit = 1
	} else if r.Blend >= 0 && r.Blend < len(blends) {
		rule = blends[r.Blend]
	}
	if rule.Fertilizer <= 0 {
		return
	}
	haveFert := g.Inv[farm.Fertilizer]
	if haveFert < 0 || haveFert > farm.InventoryLimit {
		return
	}
	q.FertilizerBefore = haveFert
	room := farm.InventoryLimit - haveFert
	q.MaxBatches = min(limit, room/rule.Fertilizer)
	for _, m := range rule.Materials {
		if m.Item == farm.Hands {
			continue
		}
		if g.Inv[m.Item] < 0 || g.Inv[m.Item] > farm.InventoryLimit {
			q.MaxBatches = 0
			return
		}
		q.MaxBatches = min(q.MaxBatches, g.Inv[m.Item]/m.Count)
	}
	if r.Batches < 1 || r.Batches > limit {
		q.Status = CompostCount
		return
	}
	q.Out = r.Batches * rule.Fertilizer
	q.RoomRequired = max(0, q.Out-room)
	q.OutputMarket = q.Out * farm.MarketQuote(farm.Fertilizer, g.Day)
	for i, m := range rule.Materials {
		if m.Item == farm.Hands {
			continue
		}
		have, need := g.Inv[m.Item], m.Count*r.Batches
		q.Lines[i] = CompostLine{Item: m.Item, Have: have, Needed: need, Short: max(0, need-have), Remaining: max(0, have-need)}
		q.InputMarket += need * farm.MarketQuote(m.Item, g.Day)
		if have < need && q.FirstMissing == farm.Hands {
			q.FirstMissing = m.Item
		}
	}
	switch {
	case q.FirstMissing != farm.Hands:
		q.Status = CompostShort
	case q.RoomRequired > 0:
		q.Status = CompostFull
	default:
		q.Status = CompostReady
		for i := range q.Lines {
			q.Lines[i].Depleted = q.Lines[i].Item != farm.Hands && q.Lines[i].Remaining == 0
		}
	}
	return
}

// MakeCompost revalidates the displayed quote including both consumed stocks,
// fertilizer room, location and day; one bag assignment commits all lines.
func MakeCompost(g *farm.State, q CompostTerms) bool {
	if g == nil || !q.CanMake() || QuoteCompost(g, q.Request) != q {
		return false
	}
	next := g.Inv
	for _, m := range q.Lines {
		if m.Item != farm.Hands {
			next[m.Item] -= m.Needed
		}
	}
	next[farm.Fertilizer] += q.Out
	g.Inv = next
	return true
}
