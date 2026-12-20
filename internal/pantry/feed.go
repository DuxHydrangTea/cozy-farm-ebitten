package pantry

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/quests"
)

const maxRations = 20 // durable farm roster capacity, not a budget or allocation

type FeedBudget struct {
	Need, Fit, HeldForOrders, HeldForRecipe, EarlierRations int
}
type ration struct {
	species, row, food int
	productive         bool
}
type prefix struct {
	cost       [maxRations + 1]int
	productive [maxRations]bool
}

// Ordered like animal_food_choices in R25 and Go's WorkPen. A test checks
// every candidate against WorkPen on an independent synthetic farm.
var foods = [farm.Bee + 1][6]int{
	farm.Chicken: {farm.Wheat, farm.Berry, farm.SnowTurnip, farm.Sunflower},
	farm.Duck:    {farm.Wheat, farm.Melon, farm.Berry, farm.SnowTurnip, farm.Sunflower},
	farm.Cow:     {farm.Wheat, farm.Pumpkin, farm.SnowTurnip},
	farm.Sheep:   {farm.Wheat, farm.Pumpkin, farm.Melon, farm.SnowTurnip, farm.MoonPlum},
	farm.Bee:     {farm.Wheat, farm.Berry, farm.Melon, farm.SnowTurnip, farm.Sunflower, farm.MoonPlum},
}

func hasAnyFeed(g *farm.State, species int) bool {
	for _, food := range foods[species] {
		if food > 0 && g.Inv[food] > 0 {
			return true
		}
	}
	return false
}

func match(r *[maxRations]ration, idx, n int, free, used *[farm.NumItems]int, seen *[farm.NumItems]bool) bool {
	for _, food := range foods[r[idx].species] {
		if food == farm.Hands || seen[food] || free[food] <= 0 {
			continue
		}
		seen[food] = true
		if used[food] < free[food] {
			r[idx].food = food
			used[food]++
			return true
		}
		for j := 0; j < n; j++ {
			if r[j].food == food && match(r, j, n, free, used, seen) {
				r[idx].food = food
				return true
			}
		}
	}
	return false
}

func tryAll(r *[maxRations]ration, n int, free *[farm.NumItems]int) int {
	var used [farm.NumItems]int
	fit := 0
	for i := 0; i < n; i++ {
		var seen [farm.NumItems]bool
		if match(r, i, n, free, &used, &seen) {
			fit++
		}
	}
	return fit
}

// On the terminal day, the first hungry animal in a pen may consume feed
// without maturing, before the second hungry one can finish. Try at most
// the actual valid pen prefixes; choose the most products then least feed.
func terminal(g *farm.State, rows *[3]Ingredient, free *[farm.NumItems]int, out *[maxRations]ration) (handled bool, fit, n int) {
	if g.Day != farm.LastDay {
		return
	}
	var pens [3]prefix
	for i, q := range rows {
		if q.FeedNeeded <= 0 {
			continue
		}
		slots, ready := 0, 0
		for _, a := range g.Animals {
			if a.Kind != q.Species || a.Progress >= 1 || paid(a) {
				continue
			}
			if hungryReachable(g, a) {
				pens[i].productive[slots] = true
				ready++
				pens[i].cost[ready] = slots + 1
			}
			slots++
			if ready == q.FeedNeeded {
				break
			}
		}
		handled = handled || pens[i].cost[q.FeedNeeded] > q.FeedNeeded
	}
	if !handled {
		return
	}
	room := 0
	for _, v := range free {
		room += min(v, maxRations)
	}
	for a := 0; a <= rows[0].FeedNeeded; a++ {
		for b := 0; b <= rows[1].FeedNeeded; b++ {
			for c := 0; c <= rows[2].FeedNeeded; c++ {
				products := a + b + c
				costs := [3]int{pens[0].cost[a], pens[1].cost[b], pens[2].cost[c]}
				total := costs[0] + costs[1] + costs[2]
				if products < fit || products == fit && total >= n || total > min(room, maxRations) {
					continue
				}
				var trial [maxRations]ration
				k := 0
				for i, cost := range costs {
					for j := 0; j < cost; j++ {
						trial[k] = ration{species: rows[i].Species, row: i, productive: pens[i].productive[j]}
						k++
					}
				}
				if tryAll(&trial, total, free) == total {
					*out = trial
					fit, n = products, total
				}
			}
		}
	}
	return
}

func feedBudget(g *farm.State, rows *[3]Ingredient) (v FeedBudget) {
	var assigned [maxRations]ration
	var eligible [farm.NumItems]bool
	for i, q := range rows {
		n := min(q.FeedNeeded, len(assigned)-v.Need)
		if n <= 0 {
			continue
		}
		for _, item := range foods[q.Species] {
			if item != farm.Hands {
				eligible[item] = true
			}
		}
		for j := 0; j < n; j++ {
			assigned[v.Need] = ration{species: q.Species, row: i, productive: true}
			v.Need++
		}
	}
	if v.Need == 0 {
		return
	}
	var due, free [farm.NumItems]int
	for _, board := range g.Quests {
		for _, q := range board {
			if q.Status == quests.Active && q.PlayableDeadline() == g.Day && q.Item > 0 && q.Item < farm.NumItems && q.Qty > 0 {
				// R25 reserves assigned full targets first and then partial
				// due stock. The final per-item amount is the total truncated
				// to the actual bag; earlier/later orders do not reserve it.
				due[q.Item] += min(q.Qty, farm.InventoryLimit)
			}
		}
	}
	for item, ok := range eligible {
		if !ok {
			continue
		}
		bag := max(0, g.Inv[item])
		orders := min(due[item], bag)
		required := 0
		for _, q := range rows {
			if q.Item == item {
				required += q.Need
			}
		}
		rec := min(required, bag-orders)
		free[item] = bag - orders - rec
		v.HeldForOrders += orders
		v.HeldForRecipe += rec
	}
	n := v.Need
	if handled, fit, slots := terminal(g, rows, &free, &assigned); handled {
		v.Fit, v.EarlierRations, n = fit, slots-fit, slots
	} else {
		v.Fit = tryAll(&assigned, n, &free)
	}
	for _, r := range assigned[:n] {
		if r.food == farm.Hands {
			continue
		}
		q := &rows[r.row]
		if r.productive {
			q.FeedFit++
		}
		if q.FeedExample == farm.Hands {
			q.FeedExample = r.food
		}
	}
	for i := range rows {
		q := &rows[i]
		if q.Source == Feed && q.FeedFit == 0 {
			q.Source = FindFeed
		}
	}
	return
}
