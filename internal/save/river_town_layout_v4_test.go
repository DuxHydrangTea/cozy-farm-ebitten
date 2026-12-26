package save

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Reconstruct the pre-decor map from the actual content, keeping the rest of
// this registry unchanged. No external fixture or user save is involved.
func priorTownV4Registry(t *testing.T) *rc.Registry {
	t.Helper()
	src := filepath.Join("..", "..", "content", "river")
	dst := t.TempDir()
	files := []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json", "town.v1.json", "town-life.v1.json", "town-animals.v1.json", "interior.v1.json"}
	added := []rc.TownPatch{
		{Kind: "grass", Rect: [4]int{23, 18, 2, 3}},
		{Kind: "grass", Rect: [4]int{23, 27, 2, 4}},
		{Kind: "cobble", Rect: [4]int{22, 64, 4, 12}},
		{Kind: "cobble", Rect: [4]int{22, 79, 4, 4}},
		{Kind: "cobble", Rect: [4]int{10, 86, 4, 14}},
		{Kind: "cobble", Rect: [4]int{33, 87, 4, 16}},
		{Kind: "road", Rect: [4]int{14, 87, 1, 3}},
		{Kind: "road", Rect: [4]int{8, 98, 2, 1}},
		{Kind: "cobble", Rect: [4]int{10, 80, 4, 27}},
		{Kind: "cobble", Rect: [4]int{22, 55, 4, 28}},
		{Kind: "cobble", Rect: [4]int{33, 81, 4, 29}},
		{Kind: "plaza", Rect: [4]int{10, 80, 1, 5}},
		{Kind: "plaza", Rect: [4]int{10, 101, 1, 5}},
		{Kind: "plaza", Rect: [4]int{22, 58, 1, 7}},
		{Kind: "plaza", Rect: [4]int{33, 80, 1, 5}},
		{Kind: "plaza", Rect: [4]int{33, 100, 1, 5}},
		{Kind: "plaza", Rect: [4]int{15, 86, 2, 4}},
	}
	for _, name := range files {
		raw, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "town.v1.json" {
			var town rc.TownSpec
			if err := json.Unmarshal(raw, &town); err != nil {
				t.Fatal(err)
			}
			// Strip only the contiguous ordered ground additions. Some individual
			// rectangles match old geometry, so do not delete by value globally.
			index := -1
			for i := 0; i+len(added) <= len(town.Ground); i++ {
				if slices.Equal(town.Ground[i:i+len(added)], added) {
					if index >= 0 {
						t.Fatal("ambiguous decor patches")
					}
					index = i
				}
			}
			if index < 0 {
				t.Fatal("candidate patches not found")
			}
			town.Ground = slices.Delete(town.Ground, index, index+len(added))
			oldCount := len(town.Fixtures)
			town.Fixtures = slices.DeleteFunc(town.Fixtures, func(f rc.TownFixture) bool { return strings.HasPrefix(f.ID, "town-v3-") })
			if oldCount-len(town.Fixtures) != 24 {
				t.Fatal("unexpected decor count")
			}
			raw, err = json.Marshal(town)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dst, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	prior, err := rc.LoadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	return prior
}

func TestTownLayoutV4OldSaveAtNewSolid(t *testing.T) {
	liveRegistry := rc.Active()
	current, err := rc.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	prior := priorTownV4Registry(t)
	if prior.Digest() == current.Digest() {
		t.Fatal("expected changed registry")
	}
	t.Cleanup(func() {
		if e := rc.Activate(liveRegistry); e != nil {
			t.Error(e)
		}
	})
	if err := rc.Activate(prior); err != nil {
		t.Fatal(err)
	}
	// Actual save-version upgrade via real gameplay through existing helpers.
	seed := r.New()
	seed.Wood = 20
	seed.Coins = 120
	seed.Economy.Bag[r.StoneItem] = 8
	seed.Economy.Bag[r.ProduceItem(r.CropWheat)] = 6
	gardenTown(t, seed)
	seed.Player = r.At(16, 6).Center()
	if who, _ := seed.GreetResident(0); who != r.KitchenChef {
		t.Fatal("resident greeting", who)
	}
	seed.Player = r.At(4, 43).Center()
	gardenDonate(t, seed, r.GardenWood, 7)
	if seed.Version != r.GardenSaveVersion || seed.CommunityGarden.Donated.Wood != 7 || seed.ResidentAffinityScore(r.KitchenChef) != 1 {
		t.Fatal("v5 gameplay contract")
	}
	raw, err := json.Marshal(seed)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		pos     world.Vec
		blocked bool
	}{
		{"bench", world.Vec{X: 448, Y: 388}, true},
		{"crate", world.Vec{X: 304, Y: 374}, true},
		{"basket", world.Vec{X: 1872, Y: 425}, true},
		{"safe-fishing", r.At(32, 119).Center(), false},
		{"safe-garden", r.At(4, 43).Center(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := rc.Activate(prior); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "river.json")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			old, rev, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			if !old.InTown() || old.Version != r.GardenSaveVersion || !old.Fits(tc.pos) {
				t.Fatal("expected legal pre-decor v5 town", tc.pos)
			}
			old.Player = tc.pos
			if err := SaveRiverObserved(path, old, &rev); err != nil {
				t.Fatal(err)
			}
			historical, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := rc.Activate(current); err != nil {
				t.Fatal(err)
			}
			if old.Fits(tc.pos) == tc.blocked {
				t.Fatal("unexpected candidate collision", tc.pos)
			}
			live, nextRev, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			untouched, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(historical, untouched) {
				t.Fatal("open rewrote old save", err)
			}
			wantPos := tc.pos
			if tc.blocked {
				a := current.Town.Portal.TownArrival
				wantPos = r.At(a[0], a[1]).Center()
			}
			if live.Player != wantPos || !live.Fits(live.Player) || live.TownVisit.Content != current.Digest() {
				t.Fatal("unsafe relocation", tc.pos, live.Player, wantPos)
			}
			old.Player = wantPos
			old.TownVisit.Content = live.TownVisit.Content
			a, _ := json.Marshal(old)
			b, _ := json.Marshal(live)
			if !bytes.Equal(a, b) {
				t.Fatal("unrelated state mutation")
			}
			if err := SaveRiverObserved(path, live, &nextRev); err != nil {
				t.Fatal(err)
			}
			again, _, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			c, _ := json.Marshal(again)
			if !bytes.Equal(b, c) {
				t.Fatal("roundtrip drift")
			}
			t.Logf("old %v -> %v; only digest/necessary relocation", tc.pos, live.Player)
		})
	}
}
