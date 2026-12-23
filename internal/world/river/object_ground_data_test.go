package river

import (
	rivercontent "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func activateObjectFixture(t *testing.T, change func(*rivercontent.ObjectDocument)) {
	t.Helper()
	original := rivercontent.Active()
	r, err := rivercontent.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	change(&r.Objects)
	p := t.TempDir()
	for n, v := range map[string]any{"objects.v1.json": r.Objects, "trees.v1.json": r.Trees, "terrain.v1.json": r.Terrain} {
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(p, n), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	custom, e := rivercontent.LoadDir(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = UseContent(custom); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := UseContent(original); e != nil {
			t.Fatal(e)
		}
	})
}

func TestObjectCollisionContentReachesSimulationAndLegacyDecode(t *testing.T) {
	old := New()
	var lamp Object
	for _, o := range old.Objects {
		if o.Kind == Lamp {
			lamp = o
			break
		}
	}
	old.Player = lamp.Anchor().Add(world.Vec{Y: -4})
	if !old.Fits(old.Player) {
		t.Fatal("formerly legal position blocked")
	}
	b, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	activateObjectFixture(t, func(d *rivercontent.ObjectDocument) {
		d.GroundProfiles["counter-test"] = rivercontent.GroundSpec{Kind: "rects", Boxes: [][4]int{{-8, -8, 8, 8}}}
		d.Objects[Lamp].Ground = "counter-test"
		d.Objects[Lamp].Name = "Demo lamp"
		d.Gate.Isolated.Box = [4]int{3, 3, 8, 6}
		d.Fence.Tiles[0] = 2
		g := d.GroundProfiles["coop-yard"]
		g.GapCells = 3
		d.GroundProfiles["coop-yard"] = g
	})
	if Catalog[Lamp].Name != "Demo lamp" || FenceTile(0) != 2 || old.Fits(old.Player) {
		t.Fatal("custom registry did not drive catalog, art and motion")
	}
	coop := Object{Kind: Coop, Foot: At(70, 103)}
	if PenRailPresent(coop, coop.Foot.Add(0, 1)) || !PenRailPresent(coop, coop.Foot.Add(0, 2)) {
		t.Fatal("pen drawing did not honor the wider gate")
	}
	shape := old.GateGroundAt(At(0, 0))
	if shape.Ground != image.Rect(3, 3, 8, 6) {
		t.Fatal("active gate geometry not read", shape)
	}
	var reopened State
	if err = json.Unmarshal(b, &reopened); err != nil {
		t.Fatal(err)
	}
	if err = reopened.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	if !reopened.Fits(reopened.Player) || reopened.Player == old.Player || !reflect.DeepEqual(old.Objects, reopened.Objects) || old.Stock != reopened.Stock {
		t.Fatal("bounded migration must change only the feet")
	}
}

func TestArchivedFootingUsesArchivedIndexWhenReservationShrinks(t *testing.T) {
	activateObjectFixture(t, func(d *rivercontent.ObjectDocument) {
		house := &d.Objects[House]
		house.Width = 3
		d.GroundProfiles[house.Ground] = rivercontent.GroundSpec{Kind: "rects", Boxes: [][4]int{{-20, -40, 20, 6}}}
	})
	s := new(State)
	house := Object{Kind: House, Foot: At(55, 126)}
	s.Objects = []Object{house}
	s.mark(0)
	s.Player = house.Anchor().Add(world.Vec{X: -31, Y: -5})
	grid := s.grid
	if !s.Fits(s.Player) || s.legacyPositionWasFree() {
		t.Fatal("a formerly solid wall outside the new narrow reservation was missed")
	}
	if grid != s.grid {
		t.Fatal("historical validation changed active grid")
	}
}
