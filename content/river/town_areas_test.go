package rivercontent

import "testing"

func TestTownHUDUsesActualDistrictInsteadOfAlwaysPlaza(t *testing.T) {
	reg, e := Bundled()
	if e != nil {
		t.Fatal(e)
	}
	town := reg.Town
	if got := town.AreaLabel(20, 51); got != "Khu chợ" {
		t.Fatal("western market", got)
	}
	if got := town.AreaLabel(20, 52); got != "Phố Mái Ngói" {
		t.Fatal("eastern district", got)
	}
	if got := town.AreaLabel(32, 118); got != "Phố Mái Ngói" {
		t.Fatal("bank", got)
	}
	town.Areas = nil
	if town.AreaLabel(32, 118) != "" || town.areaLabelsOK() != nil {
		t.Fatal("legacy pack without HUD areas")
	}
	town.Areas = []TownArea{{Name: "A", Rect: [4]int{0, 0, 4, 4}}, {Name: "B", Rect: [4]int{2, 2, 4, 4}}}
	if town.areaLabelsOK() == nil {
		t.Fatal("overlapping HUD areas accepted")
	}
}
