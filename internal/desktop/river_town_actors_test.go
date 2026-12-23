package desktop

import (
	"testing"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestTownChatterStaysInsideWorldWindow(t *testing.T) {
	for _, v := range []struct {
		x, y, w float64
		ok      bool
	}{{300, 335, 150, true}, {20, 350, 100, true}, {1260, 330, 400, true}, {-100, 330, 100, false}, {600, 146, 80, false}, {600, 688, 80, false}} {
		x, y, w, ok := townBubbleBox(v.x, v.y, v.w)
		if ok != v.ok || ok && (x < 10 || x+w > 1270 || y < 90 || y+43 > 620) {
			t.Fatal(v, x, y, w, ok)
		}
	}
}
func TestTownLiveLayerUsesActualSolesNotResidentsHome(t *testing.T) {
	town := c.TownSpec{Rows: 38, Cols: 48, Fixtures: []c.TownFixture{{Cell: [2]int{10, 3}}}, Residents: []c.TownResident{{Cell: [2]int{18, 3}}}}
	f := r.TownLifeFrame{Enabled: true, Count: 1}
	f.Actors[0].Pos = world.Vec{X: 50, Y: 41}
	layers := townActorLayers(&town, 165, f)
	if len(layers) != 4 || !layers[0].sign || !layers[1].npc || layers[1].y != 41 || !layers[2].player || layers[3].npc {
		t.Fatal(layers)
	}
	f.Actors[0].Pos.Y = 181
	layers = townActorLayers(&town, 165, f)
	if !layers[3].npc || layers[3].y != 181 {
		t.Fatal(layers)
	}
}
