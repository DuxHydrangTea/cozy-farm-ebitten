// Package outlook implements read-only counter plans. Nothing here can buy,
// sell, reserve actual goods, change the calendar, or write a profile.
package outlook

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/trade"
)

const (
	Whole = iota
	One
	Five
)

type DayQuote struct {
	Day, Unit, Fit, Payout int
	Peak                   bool
}
type MarketView struct {
	Item, Count, Best, Bag, Quantity, WalletBest, TodayValue, BestValue int
	Days                                                                [7]DayQuote
	Flat                                                                bool
	Crop, PlantSeason, PlantLevel, DaysToSow                            int
}

func Catalog() (list []int) {
	for i := 1; i < farm.NumItems; i++ {
		if farm.MarketQuote(i, 1) > 0 {
			list = append(list, i)
		}
	}
	return
}
func Market(g *farm.State, item, mode int) (v MarketView) {
	v.Best, v.WalletBest, v.PlantSeason, v.DaysToSow = -1, -1, -1, -1
	if g == nil || item <= 0 || item >= farm.NumItems || farm.MarketQuote(item, 1) == 0 || g.Day < 1 || g.Day > farm.LastDay || g.Inv[item] < 0 || g.Inv[item] > farm.InventoryLimit || g.Coins < 0 || g.Coins > trade.CoinLimit || mode < Whole || mode > Five {
		return
	}
	v.Item, v.Bag, v.Quantity, v.Flat = item, g.Inv[item], g.Inv[item], true
	if mode == One {
		v.Quantity = min(1, v.Quantity)
	} else if mode == Five {
		v.Quantity = min(5, v.Quantity)
	}
	peak := -1
	for c := farm.CropWheat; c <= farm.CropMoonPlum; c++ {
		r := farm.Rule(c)
		if r.Produce != item {
			continue
		}
		v.Crop, v.PlantSeason, v.PlantLevel = c, r.Season, r.Level
		peak = r.Season
		if c == farm.CropWheat {
			peak = 3
		}
		for n := 0; n < 28 && g.Day+n <= farm.LastDay; n++ {
			if farm.CanPlant(c, g.Day+n, g.Level) {
				v.DaysToSow = n
				break
			}
		}
		break
	}
	room := trade.CoinLimit - g.Coins
	for i := 0; i < 7 && g.Day+i <= farm.LastDay; i++ {
		d := g.Day + i
		unit := farm.MarketQuote(item, d)
		fit := min(v.Quantity, room/unit)
		row := DayQuote{Day: d, Unit: unit, Fit: fit, Payout: fit * unit, Peak: peak >= 0 && farm.Season(d) == peak}
		v.Days[i] = row
		if v.Best < 0 || row.Unit > v.Days[v.Best].Unit {
			v.Best = i
		}
		if v.WalletBest < 0 || row.Payout > v.Days[v.WalletBest].Payout {
			v.WalletBest = i
		}
		if i > 0 && row.Unit != v.Days[0].Unit {
			v.Flat = false
		}
		v.Count++
	}
	v.TodayValue = v.Quantity * v.Days[0].Unit
	v.BestValue = v.Quantity * v.Days[v.Best].Unit
	return
}
