package river

import (
	"errors"
	"reflect"
	"testing"
)

func TestForgeAxePurchasePreservesRealPartialTree(t *testing.T) {
	for _, name := range []string{"tree.oak", "tree.oak-young"} {
		t.Run(name, func(t *testing.T) {
			s, o := startWood(t, name)
			startWood := s.Wood
			if name == "tree.oak" {
				s.Player = o.Door().Center()
				if s.Use(Clear, o.Foot, At(-1, 0), 0) != 1 || s.Objects[s.Index(o.Foot)].ChopDamage != 1 {
					t.Fatal("legacy first strike")
				}
			}
			s.Coins, s.Wood = 150, 15
			s.Economy.Bag[OreItem] = 4
			s.Player = FarmTownGate().Center()
			if !s.TryTravel() {
				t.Fatal("couldn't enter town")
			}
			s.Player = At(34, 40).Center()
			ticket, err := s.PreviewForgeUpgrade(UpgradeAxe)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.CommitForgeUpgrade(ticket); err != nil {
				t.Fatal(err)
			}
			i := s.Index(o.Foot)
			if i < 0 || s.TreeStrikesRemaining(s.Objects[i]) != 1 || s.Wood != 5 || len(s.WoodDrops) != 0 {
				t.Fatal("purchase reset damage or granted tree reward")
			}
			if _, err = s.PreviewForgeUpgrade(UpgradeAxe); !errors.Is(err, ErrToolUpgradeMaxed) {
				t.Fatal(err)
			}
			s.Player = TownExit().Center()
			if !s.TryTravel() {
				t.Fatal("couldn't return to farm")
			}
			s.Player = o.Door().Center()
			if s.Use(Clear, o.Foot, At(-1, 0), 0) != 1 || s.Index(o.Foot) >= 0 || s.Wood != 5 {
				t.Fatal("remaining hit should fall and drop, not settle wood")
			}
			want := 1
			if name == "tree.oak" {
				want = 2
			}
			if len(s.WoodDrops) != want || startWood != 12 {
				t.Fatalf("drop count %d want %d", len(s.WoodDrops), want)
			}
		})
	}
}

func TestEquippedHoeRealFenceShoreBoundsAndTierZero(t *testing.T) {
	s := New()
	dir := At(0, 1)
	blocked, found := Cell{}, false
	for row := 55; row < 64 && !found; row++ {
		for col := 87; col < 101; col++ {
			p := At(row, col)
			s.Player = p.Add(0, -1).Center()
			if !s.Fits(s.Player) || !s.CanCultivate(p) || !s.CanCultivate(p.Add(0, 1)) {
				continue
			}
			if reason := s.Place(Object{Kind: Fence, Foot: p}, -1, true); reason == "" {
				blocked, found = p, true
				break
			}
		}
	}
	if !found {
		t.Fatal("no eligible fence")
	}
	if !reflect.DeepEqual(s.EquippedHoeTargets(blocked, dir), s.Targets(Hoe, blocked, dir, 0)) {
		t.Fatal("tier zero changed")
	}
	s.ToolUpgrades.Hoe = 1
	if got := s.EquippedHoeTargets(blocked, dir); len(got) != 2 || got[0].Status != Invalid || got[1].Status != Invalid {
		t.Fatalf("till through actual fence %v", got)
	}
	found = false
	for row := 1; row < Rows-1 && !found; row++ {
		for col := 1; col < Cols-1; col++ {
			p := At(row, col)
			if Land(p) == Grass && Land(p.Add(0, 1)) == Water && s.CanCultivate(p) && s.Fits(p.Center()) {
				s.Player = p.Center()
				got := s.EquippedHoeTargets(p, dir)
				if len(got) != 2 || got[0].Status != Ready || got[1].Status != Invalid {
					t.Fatalf("shore strip %v", got)
				}
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no valid shoreline fixture")
	}
	if got := s.EquippedHoeTargets(At(-1, 2), At(1, 0)); len(got) != 0 {
		t.Fatal("out of bounds anchor", got)
	}
	if got := s.EquippedHoeTargets(At(60, 87), dir); len(got) != 2 || got[0].Status != Invalid || got[1].Status != Invalid {
		t.Fatal("distant reach", got)
	}
}

func TestForgeOnlyFrontOfAuthoredBuilding(t *testing.T) {
	s := New()
	if s.AtForge() {
		t.Fatal("farm coordinates opened forge")
	}
	s.Player = FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("did not enter town")
	}
	for _, p := range []Cell{At(32, 40), At(25, 44), TownExit()} {
		s.Player = p.Center()
		if s.AtForge() {
			t.Fatal("wrong approach", p)
		}
	}
	s.Player = At(34, 40).Center()
	if !s.AtForge() || s.NearbyVenue() != "kiln-yard" || !s.Walkable(At(34, 40)) {
		t.Fatal("authored public forge entry")
	}
}
