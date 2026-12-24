package rivercontent

import "testing"

func TestTreeHarvestSchema(t *testing.T) {
	for _, bad := range []WoodProfile{{0, 2, 22}, {17, 2, 22}, {3, 0, 22}, {3, 9, 22}, {3, 2, 7}, {3, 2, 49}} {
		d := *bundledHarvest()
		d.HarvestProfiles = map[string]WoodProfile{"mature": bad, "sapling": {1, 1, 22}}
		if err := validateTrees(&d); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	d := *bundledHarvest()
	d.DefaultHarvest = "missing"
	if validateTrees(&d) == nil {
		t.Fatal("missing default")
	}
	d = *bundledHarvest()
	d.Types = append([]TreeSpec(nil), d.Types...)
	d.Types[0].HarvestProfile = "missing"
	if validateTrees(&d) == nil {
		t.Fatal("missing override")
	}
	old := historicTreeDoc()
	for _, id := range []string{"tree.oak", "tree.oak-young"} {
		s, _ := old.Lookup(id)
		now, _ := bundledHarvest().Lookup(id)
		if old.Harvest(s) != bundledHarvest().Harvest(now) {
			t.Fatal("compatibility", id)
		}
	}
	d = *bundledHarvest()
	d.HarvestProfiles = map[string]WoodProfile{"mature": {4, 4, 18}, "sapling": {2, 1, 10}}
	if err := validateTrees(&d); err != nil {
		t.Fatal(err)
	}
	if d.Harvest(d.Types[0]) != (WoodProfile{4, 4, 18}) {
		t.Fatal("authored size ignored")
	}
}
