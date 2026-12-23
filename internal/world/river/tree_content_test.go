package river

import (
	c "cozyfarm.local/golang/content/river"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Install an authored pack from disk just as the real program does. This
// creates a species without changing any Go kind/enum, asset, or game binary.
func testTreePack(t *testing.T, edit func(*c.TreeDocument)) *c.Registry {
	t.Helper()
	d := t.TempDir()
	for _, n := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "content", "river", n))
		if err != nil {
			t.Fatal(err)
		}
		if n == "trees.v1.json" {
			var doc c.TreeDocument
			if err = json.Unmarshal(b, &doc); err != nil {
				t.Fatal(err)
			}
			edit(&doc)
			b, err = json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err = os.WriteFile(filepath.Join(d, n), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := c.LoadDir(d)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}
func TestJSONOnlyTreeGenerationSaveAndReorder(t *testing.T) {
	initial := c.Active()
	t.Cleanup(func() {
		if err := c.Activate(initial); err != nil {
			t.Fatal(err)
		}
	})
	p := At(49, 81)
	const id = "tree.maple"
	def := c.TreeSpec{ID: id, Name: "Maple custom", Base: "oak", Sprite: "birch", DrawShift: [2]int{-1, -2}, Root: [4]int{-3, -2, 2, 0}, LeafSprite: "leaf.needle"}
	pack := func(d *c.TreeDocument) {
		d.Types = append(d.Types, def)
		d.Rules = append([]c.TreeRule{{Type: id, Zone: &[4]int{81, 49, 81, 49}}}, d.Rules...)
	}
	if err := c.Activate(testTreePack(t, pack)); err != nil {
		t.Fatal(err)
	}
	s := New()
	idx := s.Index(p)
	if idx < 0 {
		t.Fatal("did not generate starter oak")
	}
	check := func(s *State) {
		t.Helper()
		o := s.Objects[s.Index(p)]
		if o.TypeID != id || o.DisplayName() != def.Name || o.TreeGround().Key != def.Sprite || o.LeafSprite() != def.LeafSprite || o.TreeGround().DrawDX != def.DrawShift[0] || o.TreeGround().DrawDY != def.DrawShift[1] {
			t.Fatalf("lost authored identity, art, or pivot: %#v %#v", o, o.TreeGround())
		}
		a := o.Anchor()
		root := image.Rect(-3, -2, 2, 0).Add(image.Pt(int(a.X), int(a.Y)))
		var got []image.Rectangle
		s.CollisionRects(s.Index(p), func(r image.Rectangle) bool { got = append(got, r); return true })
		if len(got) != 1 || got[0] != root {
			t.Fatalf("collider = %v, want %v", got, root)
		}
		if s.freeBounds(float64(root.Min.X), float64(root.Min.X), float64(root.Min.Y), float64(root.Min.Y), currentGround) || !s.freeBounds(float64(root.Min.X-1), float64(root.Min.X-1), float64(root.Min.Y), float64(root.Min.Y), currentGround) {
			t.Fatal("physics did not use authored root edges")
		}
	}
	check(s)
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), id) {
		t.Fatal("stable content ID absent in save")
	}
	// First fallback no longer selects maple, and species records are reordered.
	if err = c.Activate(testTreePack(t, func(d *c.TreeDocument) {
		pack(d)
		d.Rules = d.Rules[1:]
		d.Types[0], d.Types[len(d.Types)-1] = d.Types[len(d.Types)-1], d.Types[0]
	})); err != nil {
		t.Fatal(err)
	}
	var re State
	if err = json.Unmarshal(data, &re); err != nil {
		t.Fatal(err)
	}
	if err = re.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	check(&re)
	if err = c.Activate(testTreePack(t, pack)); err != nil {
		t.Fatal(err)
	}
	// Pre-content save with old numeric family must retain the actual old oak.
	re.Objects[re.Index(p)].TypeID = ""
	if err = re.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	if got := re.Objects[re.Index(p)].TypeID; got != "tree.oak" {
		t.Fatalf("historic oak got current sampler: %q", got)
	}
	if err = re.SpawnContent("tree.unknown", p); err == nil {
		t.Fatal("unknown type was placed")
	}
	if err = re.SpawnContent(id, p); err == nil {
		t.Fatal("occupied tree allowed")
	}
	var placed bool
	for dr := -5; dr <= 5 && !placed; dr++ {
		for dc := -5; dc <= 5 && !placed; dc++ {
			q := p.Add(dr, dc)
			if re.SpawnContent(id, q) == nil {
				placed = re.Objects[re.Index(q)].TypeID == id
			}
		}
	}
	if !placed {
		t.Fatal("failed to place directly by string ID")
	}
	snapshot, err := json.Marshal(&re)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Activate(initial); err != nil {
		t.Fatal(err)
	}
	var unavailable State
	if err = json.Unmarshal(snapshot, &unavailable); err != nil {
		t.Fatal(err)
	}
	if err = unavailable.ValidateLoaded(); err == nil || !strings.Contains(err.Error(), id) {
		t.Fatalf("missing data-defined type must not silently become an oak; got %v", err)
	}
}
