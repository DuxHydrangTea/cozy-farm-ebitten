package river

import (
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"testing"
)

func TestTownCompoundPostsF8WalkingAndSweepUseIdenticalShapes(t *testing.T) {
	old := c.Active()
	t.Cleanup(func() {
		if e := UseContent(old); e != nil {
			t.Fatal(e)
		}
	})
	p, e := c.Bundled()
	if e != nil {
		t.Fatal(e)
	}
	q := townTestOpenCourt(t)
	profile := c.TownArt{ID: "town.qa-posts-only", Asset: "Outdoor decoration/Signs.png", Source: [4]int{0, 0, 32, 24}, Solids: [][4]int{{-12, -8, -9, 7}, {9, -8, 12, 7}}, SortY: 3}
	p.Town.Art = append(p.Town.Art, profile)
	p.Town.Fixtures = append(p.Town.Fixtures, c.TownFixture{ID: "qa-post-pair", Name: "Pair", Sprite: profile.ID, Cell: [2]int{q.Row, q.Col}, Service: "none"})
	dir := t.TempDir()
	for name, value := range map[string]any{"objects.v1.json": p.Objects, "trees.v1.json": p.Trees, "terrain.v1.json": p.Terrain, "town.v1.json": p.Town} {
		b, e := json.Marshal(value)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	reg, e := c.LoadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	if e = UseContent(reg); e != nil {
		t.Fatal(e)
	}
	s := New()
	enterVillage(t, s)
	v := q.Center()
	s.Player = v
	origin := image.Pt(int(v.X), int(v.Y))
	found := map[image.Rectangle]bool{}
	TownCollisionRects(func(b image.Rectangle) bool { found[b] = true; return true })
	for _, a := range profile.Solids {
		b := image.Rect(a[0], a[1], a[2], a[3]).Add(origin)
		if !found[b] || s.Fits(world.Vec{X: float64(b.Min.X), Y: v.Y}) {
			t.Fatalf("missing or nonphysical F8 shape %v", b)
		}
	}
	if !s.Fits(v) || !townSweep(v.Add(world.Vec{Y: -12}), v.Add(world.Vec{Y: 12})) {
		t.Fatal("actual gap should fit the sole")
	}
	if townSweep(v.Add(world.Vec{X: -24}), v.Add(world.Vec{X: 24})) {
		t.Fatal("swept movement missed a post despite clear endpoints")
	}
}
