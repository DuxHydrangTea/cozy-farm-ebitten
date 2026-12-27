package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"strings"
	"testing"
)

func TestUnitEconomyFarmDisplay(t *testing.T) {
	s := r.New()
	if unitPenCapacity(s, r.Coop) != 3 || warehouseSlots(100) != 2 || !strings.Contains(unitCropDetail(s, r.CropWheat), "Bán") {
		t.Fatal("legacy readout changed")
	}
	s.UnitEconomy = true
	s.Version = r.UnitEconomySaveVersion
	if unitPenCapacity(s, r.Coop) != 30 || unitPenCapacity(s, r.Barn) != 60 {
		t.Fatal("goods cap wrong")
	}
	if got := unitCropDetail(s, r.CropWheat); !strings.Contains(got, "Thu 100/lứa") || !strings.Contains(got, "6 xu/đv") {
		t.Fatal(got)
	}
	if got := warehouseSlots(9900, s.ItemStackLimit(r.ProduceItem(r.CropWheat))); got != 1 {
		t.Fatal(got)
	}
	if got := warehouseBuildPriceLine(r.Shed, s); !strings.Contains(got, "7200 xu") || !strings.Contains(got, "36 gỗ") {
		t.Fatal(got)
	}
	if got := riverBagSpaceHeader(r.FarmBagSpace{}, s); strings.Contains(got, "99 cùng loại") {
		t.Fatal(got)
	}
}
