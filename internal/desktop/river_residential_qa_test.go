package desktop

import (
	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

// Walk the real keyboard/inertia and collision handler; never assign Player.
// The data points are reachable from the original square, and the resident
// can return to both distinctly staffed shops without re-entering the farm.
func TestTownDistrictWalkAndReturnToBothServices(t *testing.T) {
	reg := c.Active()
	if len(reg.Town.Landmarks) < 3 {
		t.Fatal("district needs actual signed entrance, homes and yard")
	}
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("town-square"); err != nil {
		t.Fatal(err)
	}
	for _, p := range reg.Town.Landmarks {
		if err := g.townQAWalk(townPt(p.Cell)); err != nil {
			t.Fatalf("%s: %v", p.ID, err)
		}
		cam := g.townCamera()
		if cam.px < cam.x || cam.px > cam.x+1280 || cam.py < cam.y || cam.py > cam.y+720 {
			t.Fatal("distant home is outside playable camera", p.ID, cam)
		}
	}
	for _, id := range []string{"seed_shop", "produce_market"} {
		_, dst, err := townQACounter(id)
		if err != nil {
			t.Fatal(err)
		}
		if err = g.townQAWalk(dst); err != nil {
			t.Fatal(err)
		}
		if got := g.s.NearbyTownService(); got != id {
			t.Fatalf("reachable %s but opened %q", id, got)
		}
	}
	if err := g.townQAWalk(r.TownExit()); err != nil {
		t.Fatal(err)
	}
	if !g.s.TryTravel() || g.s.InTown() {
		t.Fatal("walkable neighbourhood trapped the player")
	}
}
