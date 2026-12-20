package main

import (
	"bytes"
	"cozyfarm.local/golang/internal/desktop"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/save"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
)

func TestNamedSwitchDirtyOrphanAndIndependentResources(t *testing.T) {
	base, e := save.OpenStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	var o desktop.Options
	if e := configureProfile(&o, base, false, false); e != nil {
		t.Fatal(e)
	}
	if o.ProfileID != "default" || o.ListFarms == nil || o.SelectFarm == nil {
		t.Fatal("missing picker")
	}
	g := farm.New()
	g.Coins = 14
	if _, e = o.SelectFarm("wild-mint", true, g); !errors.Is(e, save.ErrFarmDirty) {
		t.Fatal("discarded dirty farm", e)
	}
	if ls, e := o.ListFarms(); e != nil || len(ls) != 1 {
		t.Fatal("dirty action reserved a marker", ls, e)
	}
	if e = o.Save(g); e != nil {
		t.Fatal(e)
	}
	g, e = o.SelectFarm("wild-mint", true, g)
	if e != nil || g.Coins == 14 {
		t.Fatal("named inherited coins", e, g.Coins)
	}
	named, e := base.Farm("wild-mint")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(named.Path()); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("selection automatically saved")
	}
	g.Coins = 29
	if e = o.Save(g); e != nil {
		t.Fatal(e)
	}
	if e = o.SavePrefs(save.Preferences{Vietnamese: true}); e != nil {
		t.Fatal(e)
	}
	h, e := o.InspectHealth()
	if e != nil || h.Primary.Coins != 29 {
		t.Fatal("health read prior farm", h.Primary, e)
	}
	png, e := o.SavePhoto(1, farm.Farm, true, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(filepath.Dir(named.Path()), "screenshots", png)); e != nil {
		t.Fatal("photo not in named farm", e)
	}
	s, e := o.SelectFarm("default", false, g)
	if e != nil || s.Coins != 14 {
		t.Fatal("default farm not restored", s.Coins, e)
	}
	if _, e = o.SelectFarm("wild-mint", true, s); e == nil {
		t.Fatal("clobbered named farm")
	}
	if v, e := o.Load(); e != nil || v.Coins != 14 {
		t.Fatal("failed create switched active farm", e)
	}
	var later desktop.Options
	if e = configureProfile(&later, named, false, false); e != nil || later.Initial == nil || later.Initial.Coins != 29 || !later.Vietnamese {
		t.Fatal("named reentry/prefs", e)
	}
	// A cooperating writer may change the current store; even an apparently clean switch must refuse.
	var other desktop.Options
	if e = configureProfile(&other, base, false, false); e != nil {
		t.Fatal(e)
	}
	v := s
	v.Coins++
	if e = other.Save(v); e != nil {
		t.Fatal(e)
	}
	if _, e = o.SelectFarm("wild-mint", false, s); !errors.Is(e, save.ErrFarmStale) {
		t.Fatal("stale switch", e)
	}
	if _, e = o.Load(); e != nil {
		t.Fatal(e)
	}
	if _, e = o.SelectFarm("wild-mint", false, v); e != nil {
		t.Fatal(e)
	}
}
func TestNamedCLIOnlyExplicitSaveModes(t *testing.T) {
	for _, args := range [][]string{{"--demo", "--farm", "test"}, {"--version", "--farm", "test"}, {"--self-test", "--farm", "test"}, {"--play", "--farm", "../escaped"}, {"--recovery", "--farm", "NOT-normalized"}, {"--practice", "--farm", "test"}, {"--play", "--data-root", t.TempDir(), "--farm", "unknown"}} {
		var out bytes.Buffer
		if e := run(args, &out, &out); e == nil {
			t.Fatalf("accepted invalid %v", args)
		}
	}
}
