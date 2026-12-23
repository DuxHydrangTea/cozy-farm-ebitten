package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

// CPU-only: custom pack changes are reflected on the first draw/plan and
// walking bindings, renderer and map use identical row/column conventions.
func TestTownArtMaterialOrderAndPackReload(t *testing.T) {
	a := rc.TownSpec{Rows: 8, Cols: 9, Ground: []rc.TownPatch{{Kind: "road", Rect: [4]int{1, 2, 5, 5}}, {Kind: "plaza", Rect: [4]int{2, 3, 2, 2}}, {Kind: "grass", Rect: [4]int{3, 4, 1, 1}}}}
	var c townGroundCache
	c.resolve(&a)
	for _, v := range []struct {
		p r.Cell
		k townSurface
	}{{r.At(0, 2), townGrass}, {r.At(1, 2), townRoad}, {r.At(2, 3), townPlaza}, {r.At(3, 4), townGrass}, {r.At(5, 6), townRoad}, {r.At(-1, 3), townGrass}, {r.At(9, 5), townGrass}} {
		if got := c.surface(v.p); got != v.k {
			t.Errorf("surface %v = %v, expected %v", v.p, got, v.k)
		}
	}
	b := a
	b.Ground = []rc.TownPatch{{Kind: "plaza", Rect: [4]int{0, 0, 1, 1}}}
	c.resolve(&b)
	if c.surface(r.At(2, 3)) != townGrass || c.surface(r.At(0, 0)) != townPlaza {
		t.Fatal("previous geometry leaked into a newly loaded town")
	}
}
func TestTownDrawDepthAndCamera(t *testing.T) {
	twn := rc.TownSpec{Fixtures: []rc.TownFixture{{Cell: [2]int{12, 6}}, {Cell: [2]int{8, 6}}}, Residents: []rc.TownResident{{Cell: [2]int{12, 8}}}}
	layers := townLayers(&twn, 12*16+8)
	if len(layers) != 4 || layers[0].index != 1 || layers[1].index != 0 || !layers[2].npc || !layers[3].player {
		t.Fatal("incorrect stable actor depth", layers)
	}
	for _, v := range []struct {
		c       float64
		n, s, w int
	}{{10, 40, 1280, 0}, {5000, 64, 720, 1328}, {0, 12, 720, -168}} {
		if got := townCamAxis(v.c, v.n, v.s); got != v.w {
			t.Fatalf("camera %v: got %d", v, got)
		}
	}
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("town-square"); err != nil {
		t.Fatal(err)
	}
	cam := g.cameraPixels()
	p := g.s.Player
	if !g.s.InTown() || cam.px < cam.x || cam.px > cam.x+1280 || cam.py < cam.y || cam.py > cam.y+720 || int(p.X*2+.5) != cam.px || int(p.Y*2+.5) != cam.py {
		t.Fatalf("town player/screen disagreement %+v %+v", cam, p)
	}
	for _, b := range townWorldButtons() {
		if b.x < 0 || b.y < 0 || b.x+b.w > 1280 || b.y+b.h > 720 {
			t.Fatal("unreachable button", b)
		}
	}
}
