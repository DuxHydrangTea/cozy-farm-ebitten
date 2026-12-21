// Package bedtime is the read-only player-visible forecast from the Odin
// dusk_forecast/sleep_review screens. It never advances the day or writes a save.
package bedtime

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/quests"
	"math"
)

type Report struct {
	Day, NextDay                                      int
	Final, Festival, Required                         bool
	Plots, Harvestable, Animals, Collectible          int
	NextCrop, CropSeconds, NextProduct, AnimalSeconds int
	Due, Deliverable, FirstNeighbor, CourierCoins     int
}

var products = [...]int{0, farm.Egg, farm.DuckEgg, farm.Milk, farm.Wool, farm.Honey}

func eta(w float32) int { return max(1, int(math.Ceil(float64(w)))) }
func Forecast(s *farm.State) (r Report) {
	r.FirstNeighbor = -1
	r.CropSeconds = -1
	r.AnimalSeconds = -1
	if s == nil || s.Day < 1 || s.Day > farm.LastDay {
		return
	}
	r.Day = s.Day
	r.Final = s.Day == farm.LastDay
	if !r.Final {
		r.NextDay = s.Day + 1
		r.Festival = r.NextDay%7 == 0
		q := orders.Quote(s, false)
		if q.Status == orders.Ready {
			r.CourierCoins = q.Reward
		}
	}
	collected := [farm.NumItems]int{}
	bestCrop, bestAnimal := float32(-1), float32(-1)
	for _, p := range s.Plots[:farm.PlotCapacity(s.Level)] {
		rule := farm.Rule(p.Crop)
		if rule.Seed == 0 {
			continue
		}
		if p.Growth >= 1 {
			r.Plots++
			if s.Inv[rule.Produce]+collected[rule.Produce] < farm.InventoryLimit {
				collected[rule.Produce]++
				r.Harvestable++
			}
			continue
		}
		rate := float32(1) + .04*float32(s.Level)
		if p.Fertilized {
			rate *= 1.45
		}
		w := max(float32(0), 1-float32(p.Growth)) * float32(rule.Seconds) / rate
		if bestCrop < 0 || w < bestCrop {
			bestCrop = w
			r.CropSeconds = eta(w)
			r.NextCrop = rule.Produce
		}
	}
	fertRoom := max(0, farm.InventoryLimit-s.Inv[farm.Fertilizer])
	for _, a := range s.Animals {
		if a.Kind <= 0 || a.Kind >= len(products) {
			continue
		}
		product := products[a.Kind]
		if a.Progress >= 1 {
			r.Animals++
			if fertRoom > 0 && s.Inv[product]+collected[product] < farm.InventoryLimit {
				r.Collectible++
				fertRoom--
				collected[product]++
			}
			continue
		}
		if a.Feed <= 0 && a.Progress <= .999 {
			continue
		}
		w := max(float32(0), float32(a.Feed))
		if bestAnimal < 0 || w < bestAnimal {
			bestAnimal = w
			r.AnimalSeconds = eta(w)
			r.NextProduct = product
		}
	}
	type ref struct {
		q   quests.Record
		who int
	}
	eligible := [4]ref{}
	count := 0
	for n, board := range s.Quests {
		for j, q := range board {
			if q.Status != quests.Active || q.PlayableDeadline() != s.Day {
				continue
			}
			r.Due++
			if s.Quests.DeliveryState(n, j, s.Day, s.Coins, s.Inv) == quests.Ready {
				eligible[count] = ref{q, n}
				count++
			}
		}
	}
	bestQty := 0
	for mask := 1; mask < (1 << count); mask++ {
		var stock [farm.NumItems]int
		qty, coins, n, first := 0, 0, 0, -1
		fit := true
		for i, ref := range eligible[:count] {
			if mask&(1<<i) == 0 {
				continue
			}
			q := ref.q
			qty += q.Qty
			coins += q.Reward
			stock[q.Item] += q.Qty
			if stock[q.Item] > s.Inv[q.Item] || s.Coins > orders.CoinMax-coins {
				fit = false
				break
			}
			n++
			if first < 0 {
				first = ref.who
			}
		}
		if fit && (n > r.Deliverable || n == r.Deliverable && qty < bestQty) {
			r.Deliverable = n
			bestQty = qty
			r.FirstNeighbor = first
		}
	}
	r.Required = r.Final || r.Due > 0 || r.Plots > 0 || r.Animals > 0 || r.Festival || r.CourierCoins > 0
	return
}
