// Package persistcatalog pins the V12 save identity contract, independently
// of art and the storage layout. Extending it requires an explicit reviewed
// codec/schema migration; old IDs must not be reused.
package persistcatalog

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

const MapID = "river-v12"
const BaselineVersion = 1

var crops = [...]r.Crop{
	r.CropWheat, r.CropTomato, r.CropCarrot, r.CropEggplant, r.CropCorn,
	r.CropPumpkin, r.CropWhiteCarrot, r.CropCabbage, r.CropCucumber,
	r.CropChili, r.CropRedPepper, r.CropYellowPepper, r.CropGreenPepper,
	r.CropWatermelon, r.CropSunflower, r.CropGarlic, r.CropPotato,
	r.CropStrawberry, r.CropBeetroot, r.CropBrownOnion, r.CropLeek,
	r.CropGrape, r.CropPurpleBerry, r.CropApple, r.CropCherry, r.CropPeach,
	r.CropPear, r.CropRedBerry,
}
var otherItems = [...]r.FarmItem{
	r.RationItem, r.EggItem, r.MilkItem, r.FlourItem, r.CheeseItem,
	r.LegacyItem, r.StoneItem, r.OreItem, r.BerryJamItem, r.FruitJuiceItem,
	r.CommonFishItem, r.RiverFishItem, r.RareFishItem, r.OmeletteItem,
	r.BreadItem, r.SaladItem, r.CookedFishItem, r.FruitTartItem, r.HoneyItem,
}
var objectIDs = [...]string{
	"house", "shed", "well", "barn", "coop", "glass", "mill", "windmill", "stall",
	"fence", "gate", "path", "bloom", "bench", "lamp", "oak", "birch", "spruce",
	"rock", "weed", "barrel", "planter", "hay", "scarecrow", "sign", "picnic", "silo", "hive",
}
var kinds = [...]r.Kind{
	r.House, r.Shed, r.Well, r.Barn, r.Coop, r.Glass, r.Mill, r.Windmill, r.Stall,
	r.Fence, r.Gate, r.Path, r.Bloom, r.Bench, r.Lamp, r.Oak, r.Birch, r.Spruce,
	r.Rock, r.Weed, r.Barrel, r.Planter, r.Hay, r.Scarecrow, r.Sign, r.Picnic, r.Silo, r.Hive,
}

// V12 owned-build-stock kinds, not every object kind. Path was removed
// from player construction; natural objects and mandatory buildings are not
// shortcuts except Shed, which is explicitly buildable.
var buildable = [...]bool{
	false, true, false, true, true, true, true, true, true,
	true, true, false, true, true, true, false, false, false,
	false, false, true, true, true, true, true, true, true, true,
}
var terrains = [...]r.Terrain{r.Grass, r.Road, r.Water, r.Bridge, r.Falls, r.Dock}

// ValidV12ItemID is deliberately frozen to V12, not the current maximum ID.
func ValidV12ItemID(id int) bool {
	return id >= 0 && id < 28 || id >= 32 && id < 60 || id >= 64 && id < 83
}

// CheckV12Catalog catches ID changes before a codec is attached to V12 data.
// Legacy names are aliases only: they never allocate extra numeric slots.
func CheckV12Catalog() error {
	if r.QuickEmpty != 0 || r.QuickMaterials != 1 || r.QuickSlotCount != 3 {
		return fmt.Errorf("V12 shortcut namespace drift")
	}
	if len(r.Crops()) != len(crops) || int(r.FarmItemCount) != 83 || int(r.Count) != len(kinds) {
		return fmt.Errorf("V12 catalog count drift: explicit migration required")
	}
	for i, c := range crops {
		if int(c) != i || !c.Valid() || r.SeedItem(c) != r.FarmItem(i) || r.ProduceItem(c) != r.FarmItem(32+i) || r.QuickSeed(c) != r.QuickItemID(256+i) {
			return fmt.Errorf("V12 crop slot %d drift", i)
		}
		if c.Orchard() != (i >= 23 && i <= 26) {
			return fmt.Errorf("V12 orchard interpretation at crop %d drift", i)
		}
	}
	if r.CropOrangePepper != r.CropYellowPepper || r.CropGreenSquash != r.CropWatermelon || r.CropWhiteOnion != r.CropGarlic || r.CropRadish != r.CropBeetroot {
		return fmt.Errorf("V12 crop aliases drift")
	}
	for i, id := range otherItems {
		if int(id) != i+64 {
			return fmt.Errorf("V12 item slot %d drift", i+64)
		}
	}
	for i := -1; i <= int(r.FarmItemCount); i++ {
		item := r.FarmItem(i)
		info, ok := r.FarmItemInfo(item)
		want := ValidV12ItemID(i)
		if item.Valid() != want || ok != want || ok && info.ID != item {
			return fmt.Errorf("V12 item validity drift at %d", i)
		}
	}
	for i, k := range kinds {
		s := r.ObjectSpecFor(k)
		if int(k) != i || s.Slot != i || s.ID != objectIDs[i] {
			return fmt.Errorf("V12 object slot %d drift", i)
		}
		want := r.QuickEmpty
		if buildable[i] {
			want = r.QuickItemID(i + 2)
		}
		got := r.QuickConstruction(k)
		decoded, ok := r.QuickItemID(i + 2).Construction()
		if got != want || ok != buildable[i] || ok && decoded != k {
			return fmt.Errorf("V12 construction shortcut %d drift", i)
		}
	}
	for i := 0; i <= 65535; i++ {
		id := r.QuickItemID(i)
		crop, seed := id.Seed()
		wantSeed := i >= 256 && i < 284
		if seed != wantSeed || seed && int(crop) != i-256 {
			return fmt.Errorf("V12 seed shortcut decoding drift at %d", i)
		}
		kind, construction := id.Construction()
		wantConstruction := i >= 2 && i < 2+len(buildable) && buildable[i-2]
		if construction != wantConstruction || construction && int(kind) != i-2 {
			return fmt.Errorf("V12 build shortcut decoding drift at %d", i)
		}
	}
	for i, terrain := range terrains {
		if int(terrain) != i {
			return fmt.Errorf("V12 terrain slot %d drift", i)
		}
	}
	return nil
}
