package bedtime

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/quests"
	"testing"
)

func TestOriginalDuskReport(t *testing.T) {
	g := farm.New()
	g.Day = 23
	g.Level = 2
	g.Clock = farm.Dusk
	r := Forecast(&g)
	if r.Required || r.CropSeconds != -1 || r.AnimalSeconds != -1 {
		t.Fatal(r)
	}
	g.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	g.Animals[0] = farm.Animal{Kind: farm.Chicken, Progress: 1}
	g.Animals[1] = farm.Animal{Kind: farm.Chicken, Progress: .55}
	g.Plots[1] = farm.Plot{Crop: farm.CropWheat, Growth: .5, Fertilized: true}
	g.Plots[2] = farm.Plot{Crop: farm.CropBerry, Growth: .1}
	g.Plots[35] = farm.Plot{Crop: farm.CropWheat, Growth: .999}
	g.Animals[2] = farm.Animal{Kind: farm.Cow, Feed: 29.5, Progress: .67}
	g.Animals[3] = farm.Animal{Kind: farm.Duck, Feed: 8.1, Progress: .89}
	before := g
	r = Forecast(&g)
	if g != before || r.Plots != 1 || r.Animals != 1 || !r.Required || r.CropSeconds != 27 || r.AnimalSeconds != 9 || r.NextProduct != farm.DuckEgg {
		t.Fatal(r)
	}
	g.Animals[4] = farm.Animal{Kind: farm.Cow, Progress: .9999}
	r = Forecast(&g)
	if r.AnimalSeconds != 1 || r.NextProduct != farm.Milk {
		t.Fatal(r)
	}
}
func TestSharedBagRoomAndDeadlineSubsets(t *testing.T) {
	g := farm.New()
	g.Day = 2
	g.Level = 2
	g.Clock = farm.Dusk
	g.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	g.Plots[1] = g.Plots[0]
	g.Plots[2] = farm.Plot{Crop: farm.CropBerry, Growth: 1}
	g.Animals[0] = farm.Animal{Kind: farm.Chicken, Progress: 1}
	g.Animals[1] = farm.Animal{Kind: farm.Duck, Progress: 1}
	g.Inv[farm.Wheat] = 998
	g.Inv[farm.Berry] = 999
	g.Inv[farm.Fertilizer] = 998
	r := Forecast(&g)
	if r.Plots != 3 || r.Harvestable != 1 || r.Animals != 2 || r.Collectible != 1 {
		t.Fatal(r)
	}
	g.Quests = [2][2]quests.Record{}
	g.Inv[farm.Wheat] = 3
	for n, q := range []int{3, 2} {
		g.Quests[n][0] = quests.Record{Status: quests.Active, OfferDay: 1, Deadline: 2, Qty: q, Reward: 30, Item: farm.Wheat}
	}
	r = Forecast(&g)
	if r.Due != 2 || r.Deliverable != 1 || r.FirstNeighbor != 1 || r.CourierCoins <= 0 {
		t.Fatal(r)
	}
	g.Coins = orders.CoinMax
	r = Forecast(&g)
	if r.Due != 2 || r.Deliverable != 0 || r.CourierCoins != 0 {
		t.Fatal(r)
	}
}
func TestTomorrowFinalAndFestival(t *testing.T) {
	g := farm.New()
	g.Day = 6
	r := Forecast(&g)
	if !r.Festival || !r.Required || r.NextDay != 7 {
		t.Fatal(r)
	}
	g.Day = farm.LastDay
	g.Inv[farm.Wheat] = 999
	r = Forecast(&g)
	if !r.Final || !r.Required || r.NextDay != 0 || r.CourierCoins != 0 {
		t.Fatal(r)
	}
}
