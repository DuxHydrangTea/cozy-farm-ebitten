package bag

import (
	f "cozyfarm.local/golang/internal/farm"
	"reflect"
	"strings"
	"testing"
)

func ids(h []Hit) []int {
	var a []int
	for _, v := range h {
		a = append(a, v.Item)
	}
	return a
}
func TestFinderFamiliesLanguagesAndRank(t *testing.T) {
	g := f.New()
	for i := 1; i < f.NumItems; i++ {
		g.Inv[i] = 3
	}
	g.Inv[0] = 20
	want := map[string][]int{
		"seeds":               {f.WheatSeed, f.BerrySeed, f.MelonSeed, f.PumpkinSeed, f.SnowTurnipSeed, f.SunflowerSeed, f.MoonPlumSeed},
		"nông sản":            {f.Wheat, f.Berry, f.Melon, f.Pumpkin, f.SnowTurnip, f.Sunflower, f.MoonPlum},
		"chăn nuôi":           {f.Egg, f.Milk, f.Wool, f.DuckEgg, f.Honey},
		"crafted":             {f.Bread, f.Cheese, f.WoolCake, f.BerryTart, f.SunflowerCrunch, f.MoonPreserve},
		"vật tư":              {f.Fertilizer},
		"sunflower hạt giống": {f.SunflowerSeed},
		"hẠt wheat":           {f.WheatSeed}, "duck trỨng": {f.DuckEgg}, "LÚA MÌ": {f.Wheat, f.WheatSeed},
		"wh": {f.WheatSeed, f.Wheat}, "hea": {f.WheatSeed, f.Wheat}, "mứt mận": {f.MoonPreserve},
		"animal crops": nil, "wheat chăn nuôi": nil}
	before := g
	for k, x := range want {
		if a := ids(Search(&g, k)); !reflect.DeepEqual(a, x) {
			t.Fatalf("%q got %v want %v", k, a, x)
		}
	}
	if before != g {
		t.Fatal("mutated actual inventory")
	}
}
func TestFinderAmountsNormalizedAndBagOnly(t *testing.T) {
	g := f.New()
	g.Inv[f.WheatSeed] = 8
	g.Inv[f.Wheat] = 3
	g.Inv[f.Egg] = 1
	g.Inv[f.Berry] = 2
	g.Stash[f.Cheese] = 7
	for q, w := range map[string][]int{
		"min 3": {f.WheatSeed, f.Wheat}, "max 2": {f.Berry, f.Egg}, "max 8 min 3": {f.WheatSeed, f.Wheat}, "min 3 min 7 max 8": {f.WheatSeed}, "tối đa 3 nông sản ít nhất 3": {f.Wheat}, "crop min 2 max 3": {f.Wheat, f.Berry}, "min 0003": {f.WheatSeed, f.Wheat}, "max 0": nil, "max 10 cheese": nil, "min": nil, "max eggs": nil, "min 3 max 1": nil, "min 99999999999999999999999999": nil,
	} {
		if a := ids(Search(&g, q)); !reflect.DeepEqual(a, w) {
			t.Fatalf("%q got %v want %v", q, a, w)
		}
	}
	if Normalize("  ĐẬU--ĐỎ  42 ").Value() != "dau do 42" || Normalize("lúa mì").Value() != "lua mi" || Normalize("雪\t;🌻").Value() != "" {
		t.Fatal("normalization")
	}
	if a := Normalize(strings.Repeat("1", 40)); len(a) != 32 || len(a.Add('b')) != 32 || !strings.HasSuffix(a.Back().Add('b').Value(), "b") {
		t.Fatal("input boundary")
	}
	x := Input("a").Add('-')
	if x.Value() != "a" || x.Add(' ') != x || x.Add('Đ').Value() != "a d" {
		t.Fatal("trailing space editing")
	}
}
func TestSatchelTemporaryAssignAndReset(t *testing.T) {
	g := f.New()
	before := g
	if !Equip(&g, f.SnowTurnipSeed) || g.SelectedItem() != f.SnowTurnipSeed || g.BarCustom || g.Slot != 0 || g.Inv != before.Inv {
		t.Fatal("pin or empty stock")
	}
	if !SelectSlot(&g, 0) || g.SelectedItem() != 0 || g.ToolPin != 0 || SelectSlot(&g, -1) {
		t.Fatal("direct clear")
	}
	if !Equip(&g, f.WheatSeed) || g.Slot != 1 || g.ToolPin != 0 {
		t.Fatal("bound slot")
	}
	if Assign(&g, 0, f.BerrySeed) || Assign(&g, 9, f.BerrySeed) || Assign(&g, 1, f.Egg) || Equip(&g, f.Bread) {
		t.Fatal("ineligible")
	}
	if !Assign(&g, 7, f.WheatSeed) || !g.BarCustom || g.Slot != 7 || BoundSlot(&g, f.WheatSeed) != 7 || Layout(&g)[1] != f.WheatSeed {
		t.Fatal("duplicate allowed")
	}
	g.ToolPin = f.Cheese
	if g.SelectedItem() != f.WheatSeed {
		t.Fatal("ineligible pin used")
	}
	Reset(&g)
	if g.BarCustom || g.ToolPin != 0 || g.Inv != before.Inv || g.Stash != before.Stash || g.Coins != before.Coins || Layout(&g)[7] != f.Berry {
		t.Fatal("reset")
	}
	if Grid(1, 1, 1) != 4 || Grid(16, 1, 1) != 16 || Grid(17, -1, -1) != 17 || Grid(26, 0, 1) != 26 {
		t.Fatal("grid parity")
	}
}
