package trade

import (
	"testing"

	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

func lastSlotState() f.State {
	g := f.New()
	g.Area, g.Player = f.Town, world.Stalls[Livestock]
	g.Level, g.Coins = 3, 240
	for i := range g.Animals {
		g.Animals[i].Kind = i/5 + 1
	}
	g.Animals[4] = f.Animal{}
	return g
}

func TestLivestockLastSlotWarnsBeeAndKeepsExactPurchase(t *testing.T) {
	g := lastSlotState()
	before := g
	rows := Rows(&g, Livestock, false)
	chicken := rows[f.Chicken-1]
	if chicken.Reason != "" || chicken.Total != 240 || LastSlotWarning(chicken) != f.Bee ||
		AnimalLastSlotMissing(&g, f.Chicken) != f.Bee || g != before {
		t.Fatal("missing read-only genuine pre-bee warning", chicken)
	}
	if rows[f.Duck-1].Reason == "" || LastSlotWarning(rows[f.Duck-1]) != f.BeastNone ||
		LastSlotWarning(rows[f.Bee-1]) != f.BeastNone || LastSlotWarning(Offer{}) != f.BeastNone {
		t.Fatal("blocked offers never advertise last-slot purchase")
	}
	got, ok := Apply(&g, chicken)
	if !ok || got.Count != 1 || got.DeltaCoins != -240 || got.BlockedSpecies != f.Bee || g.Coins != 0 || g.Animals[4].Kind != f.Chicken {
		t.Fatal("purchase false or bad typed receipt", got)
	}
	before = g
	stale, ok := Apply(&g, chicken)
	if ok || stale.BlockedSpecies != f.BeastNone || g != before {
		t.Fatal("stale repeated purchase fabricated a receipt or changed state")
	}
}

func TestLivestockLastRepresentedSpeciesSuppressesWarning(t *testing.T) {
	g := lastSlotState()
	g.Level, g.Coins = 4, 405
	bee := Rows(&g, Livestock, false)[f.Bee-1]
	if LastSlotWarning(bee) != f.BeastNone || AnimalLastSlotMissing(&g, f.Bee) != f.BeastNone {
		t.Fatal("last missing species should not warn about itself")
	}
	r, ok := Apply(&g, bee)
	if !ok || r.BlockedSpecies != f.BeastNone || g.Animals[4].Kind != f.Bee || g.Coins != 0 {
		t.Fatal("last slot Bee false positive", r)
	}
	g = lastSlotState()
	for i, a := range g.Animals {
		if a.Kind == f.Sheep {
			g.Animals[i].Kind = f.Bee
		}
	}
	if AnimalLastSlotMissing(&g, f.Chicken) != f.Sheep ||
		AnimalLastSlotMissing(&g, f.Sheep) != f.BeastNone {
		t.Fatal("existing Bee uses first remaining nonplanned species")
	}
	g.Animals[0] = f.Animal{}
	if AnimalLastSlotMissing(&g, f.Chicken) != f.BeastNone || AnimalLastSlotMissing(nil, f.Chicken) != f.BeastNone ||
		AnimalLastSlotMissing(&g, -1) != f.BeastNone {
		t.Fatal("not a valid last slot")
	}
}
