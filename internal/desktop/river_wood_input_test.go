package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"strings"
	"testing"
)

func TestNativeAxeLocksToSingleImpact(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s, dir: r.At(-1, 0), tool: r.Clear, moving: -1}
	var pt r.Cell
	for _, o := range s.Objects {
		if o.TypeID == "tree.oak" && s.Fits(o.Door().Center()) {
			pt = o.Foot
			break
		}
	}
	s.Player = pt.Add(1, 0).Center()
	step := func(in riverInput) {
		t.Helper()
		if err := g.stepRiver(in, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	hit := func() int { return s.Objects[s.Index(pt)].ChopDamage }
	step(riverInput{use: true, down: true})
	for range 35 {
		step(riverInput{down: true})
	}
	if hit() != 0 || g.swing != nil {
		t.Fatal("holding damaged a tree")
	}
	step(riverInput{})
	if g.swing == nil {
		t.Fatal("release did not start")
	}
	for range 3 {
		step(riverInput{})
	}
	step(riverInput{cancel: true})
	if hit() != 0 || g.swing != nil || len(g.effects) > 0 {
		t.Fatal("cancel at contact must suppress hit and FX")
	}
	step(riverInput{use: true})
	for range 3 {
		step(riverInput{})
	}
	if hit() != 0 {
		t.Fatal("early impact")
	}
	step(riverInput{})
	if hit() != 1 || len(g.effects) != 1 || !g.effects[0].survivingTree || !strings.Contains(g.riverHUDText(false), "còn 2 nhát") {
		t.Fatal("missing partial hit/feedback", g.riverHUDText(false))
	}
	for range 26 {
		step(riverInput{})
	}
	if hit() != 1 || len(s.WoodDrops) != 0 || s.Wood != 12 {
		t.Fatal("repeat hit")
	}
}
