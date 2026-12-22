package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverFarmBagReadoutShowsOccupiedSlotsAndExactItemRoom(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		g := farmCheckGame()
		if err := g.prepareRiverBagSpaceProof(blocked); err != nil {
			t.Fatal(err)
		}
		space, detail := g.farmBagSpaceReadout()
		header := riverBagSpaceHeader(space)
		if !detail || !strings.Contains(header, "36/36") || !strings.Contains(header, "99 cùng loại/ô") {
			t.Fatal("header doesn't distinguish same-kind stacks", header, detail)
		}
		want := "Còn chỗ cho 5"
		if blocked {
			want = "Món này hết chỗ"
		}
		if got := riverBagItemRoom(space); got != want {
			t.Fatal(got, want)
		}
		g.farmPanel.shipFilter = shipAll
		g.farmPanel.item = r.MilkItem
		space, detail = g.farmBagSpaceReadout()
		if !detail || space.ItemRoom != 0 {
			t.Fatal("item identity lost", space)
		}
		if g.s.BagQty(r.EggItem) != r.StackLimit-spaceForEggs(blocked) || g.s.ShipQty(r.EggItem) != 20 {
			t.Fatal("readout changed storage")
		}
	}
}
func spaceForEggs(blocked bool) int {
	if blocked {
		return 0
	}
	return 5
}
