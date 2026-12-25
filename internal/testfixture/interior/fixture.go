// Package interior provides explicitly synthetic geometry for headless tests;
// none of these names/frames are a real art audit or shipped asset mapping.
package interior

import (
	rc "cozyfarm.local/golang/content/river"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func Document() rc.InteriorDocument {
	tile := rc.InteriorArt{Asset: "fixtures/synthetic-floor.png", Atlas: [2]int{16, 16}, Source: [4]int{0, 0, 16, 16}}
	art := func(w, h int) rc.InteriorArt {
		return rc.InteriorArt{Asset: "fixtures/synthetic-prop.png", Atlas: [2]int{w, h}, Source: [4]int{0, 0, w, h}, Pivot: [2]int{w / 2, h - 4}}
	}
	approach := [2]int{0, 16}
	r := &rc.InteriorRoom{ID: "test.room", Size: [2]int{192, 160}, Walk: [4]int{16, 32, 176, 160}, Door: [2]int{96, 148}, DoorClear: [4]int{80, 136, 112, 160}, Floor: tile,
		Walls: []rc.InteriorTile{{Art: tile, At: [2]int{0, 0}}},
		Decor: []rc.InteriorDecor{
			{ID: "test.chair", Name: "Ghế thử", Art: art(16, 16), Foot: [4]int{-8, -4, 8, 4}, Step: 4, Price: 5},
			{ID: "test.bed", Name: "Giường thử", Art: art(32, 32), Foot: [4]int{-16, -12, 16, 4}, Step: 16, Price: 12, Approach: &approach},
			{ID: "test.table", Name: "Bàn thử", Art: art(32, 32), Foot: [4]int{-16, -12, 16, 4}, Step: 16, Price: 8},
			{ID: "test.plant", Name: "Chậu thử", Art: art(16, 16), Foot: [4]int{-4, -3, 4, 3}, Step: 4, Price: 3},
		},
	}
	return rc.InteriorDocument{Version: 1, Room: r}
}
func Activate(t testing.TB) {
	t.Helper()
	old := rc.Active()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("fixture source location")
	}
	src := filepath.Join(filepath.Dir(file), "..", "..", "..", "content", "river")
	dst := t.TempDir()
	for _, name := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json", "town.v1.json", "town-life.v1.json", "town-animals.v1.json"} {
		b, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dst, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	b, err := json.Marshal(Document())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dst, "interior.v1.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	pack, err := rc.LoadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	if err = rc.Activate(pack); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rc.Activate(old); err != nil {
			t.Error(err)
		}
	})
}
