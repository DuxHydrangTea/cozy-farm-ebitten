package desktop

import (
	"cozyfarm.local/golang/internal/activities"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/world"
	"testing"
)

func TestNewScenesUseRealVenueRoutes(t *testing.T) {
	for _, scene := range []string{"pair", "courier", "crops", "herd"} {
		g := testDesktop()
		if err := g.setupSmoke(scene); err != nil {
			t.Fatal(scene, err)
		}
		switch scene {
		case "pair":
			if g.menu != pairBench || g.commerce.recipes != [2]int{0, 1} || g.commerce.counts != [2]int{2, 3} || g.commerceSnapshot().pair.Status != activities.PairReady {
				t.Fatal("pair", g.commerce)
			}
		case "courier":
			if g.menu != courier || g.commerceSnapshot().order.Status != orders.Ready || g.state.OrderClaimDay == g.state.Day {
				t.Fatal("courier", g.commerce)
			}
		case "herd":
			if g.menu != playing || g.state.Animals[6].Kind != farm.Bee || g.state.Clock <= 4 {
				t.Fatal("herd")
			}
		case "crops":
			if g.menu != playing || g.state.Plots[6].Crop != farm.CropMoonPlum || g.state.Plots[2].Growth != 1 {
				t.Fatal("crops")
			}
		}
	}
}
func TestOrdinaryStorageOneStepButChangedOrderRiskRejects(t *testing.T) {
	g := testDesktop()
	g.state.Player = world.ChestPos
	g.state.Inv = [farm.NumItems]int{}
	g.state.Inv[farm.Wheat] = 4
	g.state.Day = 2
	g.step(input{slot: -1, openChest: true})
	neutralActivity(g)
	if g.activities.transfer.Impact.Risky() {
		t.Fatal("4→3 should still fit today's delivery")
	}
	g.step(input{slot: -1, ok: true})
	if g.activities.armed || g.state.Inv[farm.Wheat] != 3 || g.state.Stash[farm.Wheat] != 1 {
		t.Fatal("safe deposit should execute once")
	}
	neutralActivity(g)
	if !g.activities.transfer.Impact.CourierLost {
		t.Fatal("3→2 loses today's delivery")
	}
	g.step(input{slot: -1, ok: true})
	if !g.activities.armed {
		t.Fatal("missing warning")
	}
	neutralActivity(g)
	g.state.OrderClaimDay = 2
	g.step(input{slot: -1, ok: true})
	if g.state.Inv[farm.Wheat] != 3 {
		t.Fatal("stale risk witness executed")
	}
}
