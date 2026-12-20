// Package activities implements transient, explicitly reviewed farm actions.
// No function performs I/O or implicitly moves the player, advances a clock or saves.
package activities

import (
	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/world"
	"sort"
)

type Status int

const (
	Unavailable Status = iota
	Remote
	SourceEmpty
	Full
	Locked
	AllFit
	Ready
	Stale
	Done
)
const (
	All = iota
	Supplies
	Crops
	Livestock
	Artisan
)

func Category(i int) int {
	if i <= 0 || i >= f.NumItems {
		return All
	}
	if f.SeedCrop(i) != 0 || i == f.Fertilizer {
		return Supplies
	}
	switch i {
	case f.Wheat, f.Berry, f.Melon, f.Pumpkin, f.SnowTurnip, f.Sunflower, f.MoonPlum:
		return Crops
	case f.Egg, f.DuckEgg, f.Milk, f.Wool, f.Honey:
		return Livestock
	case f.Bread, f.Cheese, f.WoolCake, f.BerryTart, f.SunflowerCrunch, f.MoonPreserve:
		return Artisan
	}
	return All
}
func ChestRows(g *f.State, filter int, sourceOnly, deposit bool) []int {
	if g == nil {
		return nil
	}
	items := make([]int, 0, f.NumItems-1)
	for i := 1; i < f.NumItems; i++ {
		cat := Category(i)
		if cat == All || filter != All && cat != filter {
			continue
		}
		if sourceOnly {
			if deposit && g.Inv[i] <= 0 || !deposit && g.Stash[i] <= 0 {
				continue
			}
		} else if g.Inv[i] <= 0 && g.Stash[i] <= 0 {
			continue
		}
		items = append(items, i)
	}
	sort.Slice(items, func(a, b int) bool { return f.ItemName(items[a]) < f.ItemName(items[b]) })
	return items
}

type Transfer struct {
	Impact                                                orders.Impact
	Status                                                Status
	Item, Amount, Limit, Bag, Chest, BagAfter, ChestAfter int
	Deposit                                               bool
	day, want                                             int
	at                                                    f.Vec
}

func ChestQuote(g *f.State, item, wanted int, deposit bool) (q Transfer) {
	if g == nil || Category(item) == All || wanted < 0 {
		return
	}
	if !world.ChestNear(world.Area(g.Area), g.Player) {
		q.Status = Remote
		return
	}
	q = Transfer{Item: item, Deposit: deposit, day: g.Day, want: wanted, at: g.Player, Bag: g.Inv[item], Chest: g.Stash[item], BagAfter: g.Inv[item], ChestAfter: g.Stash[item]}
	if q.Bag < 0 || q.Bag > f.InventoryLimit || q.Chest < 0 || q.Chest > f.InventoryLimit {
		return
	}
	source, room := q.Bag, f.InventoryLimit-q.Chest
	if !deposit {
		source, room = q.Chest, f.InventoryLimit-q.Bag
	}
	if source == 0 {
		q.Status = SourceEmpty
		return
	}
	if room == 0 {
		q.Status = Full
		return
	}
	q.Status = Ready
	q.Limit = min(source, room)
	q.Amount = min(wanted, q.Limit)
	if deposit && q.Amount > 0 {
		q.Impact = orders.DepositImpact(g, item, q.Amount)
	}
	delta := q.Amount
	if !deposit {
		delta = -delta
	}
	q.BagAfter -= delta
	q.ChestAfter += delta
	return
}
func ChestApply(g *f.State, q Transfer) bool {
	if q.Status != Ready || q.Amount < 1 || ChestQuote(g, q.Item, q.want, q.Deposit) != q {
		return false
	}
	g.Inv[q.Item], g.Stash[q.Item] = q.BagAfter, q.ChestAfter
	return true
}
