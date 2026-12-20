package activities

import f "cozyfarm.local/golang/internal/farm"

type Collection struct {
	revision                                                        uint64
	Status                                                          Status
	Species, Product, Ready, Fit, Left, ProductRoom, FertilizerRoom int
	slots                                                           [20]int
	roster                                                          [20]f.Animal
	day, level                                                      int
	player                                                          f.Vec
	clock                                                           float64
}

var product = [...]int{0, f.Egg, f.DuckEgg, f.Milk, f.Wool, f.Honey}
var unlock = [...]int{0, 0, 1, 2, 3, 4}

// CollectQuote is for the partial-collection panel only. An ordinary E/Shift+E still uses WorkPen.
func CollectQuote(g *f.State, b int) (q Collection) {
	if g == nil || b < 1 || b > f.Bee {
		return
	}
	q.Species = b
	if g.Level < unlock[b] {
		q.Status = Locked
		return
	}
	t := g.Target()
	if g.Area != f.Farm || t.Kind != "pen" || t.Index != b {
		q.Status = Remote
		return
	}
	q.Product = product[b]
	a, z := g.Inv[q.Product], g.Inv[f.Fertilizer]
	if a < 0 || a > f.InventoryLimit || z < 0 || z > f.InventoryLimit {
		return
	}
	q.day, q.level, q.player, q.clock = g.Day, g.Level, g.Player, g.Clock
	q.revision = g.RosterRevision
	q.ProductRoom = f.InventoryLimit - a
	q.FertilizerRoom = f.InventoryLimit - z
	for i, animal := range g.Animals {
		if animal.Kind == b {
			q.roster[i] = animal
			if animal.Progress >= 1 {
				q.slots[q.Ready] = i
				q.Ready++
			}
		}
	}
	q.Fit = min(q.Ready, q.ProductRoom, q.FertilizerRoom)
	q.Left = q.Ready - q.Fit
	switch {
	case q.Ready == 0:
		q.Status = SourceEmpty
	case q.Fit == 0:
		q.Status = Full
	case q.Fit >= q.Ready:
		q.Status = AllFit
	default:
		q.Status = Ready
	}
	return
}

// Consume only a revalidated snapshot of the displayed partial reward. Never feed,
// consume a reservation, transfer chest stock or mutate another pen.
func CollectApply(g *f.State, q Collection) bool {
	if q.Status != Ready || q.Fit <= 0 || q.Fit >= q.Ready || CollectQuote(g, q.Species) != q {
		return false
	}
	bag, animals := g.Inv, g.Animals
	bag[q.Product] += q.Fit
	bag[f.Fertilizer] += q.Fit
	for _, i := range q.slots[:q.Fit] {
		a := &animals[i]
		if a.Kind != q.Species || a.Progress < 1 {
			return false
		}
		a.Feed = 0
		a.Progress = 0
	}
	g.Inv, g.Animals = bag, animals
	return true
}
