package desktop

import (
	"strings"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/actors"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestSurfaceMiningThroughSwingInput(t *testing.T) {
	s := r.New()
	p := r.At(64, 98)
	s.Player = p.Add(1, 0).Center()
	g := &riverGame{s: s, dir: r.At(-1, 0), tool: r.Clear, moving: -1}
	step := func(in riverInput) {
		t.Helper()
		if err := g.stepRiver(in, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	hits := func() int { n, _ := s.SurfaceResourceAt(p); return n.Remaining }
	step(riverInput{use: true, down: true})
	for range 25 {
		step(riverInput{use: true, down: true})
	}
	if g.swing != nil || hits() != 3 {
		t.Fatal("held/mixed use fired early")
	}
	step(riverInput{})
	if g.swing == nil || g.swing.action != actors.Mine || g.swing.mining.node.ID != "yard.ore.south" {
		t.Fatal("wrong queued impact")
	}
	for range poseTicks - 1 {
		step(riverInput{})
	}
	step(riverInput{cancel: true})
	if g.swing != nil || hits() != 3 || len(g.effects) != 0 {
		t.Fatal("cancel at impact damaged node")
	}
	step(riverInput{use: true})
	step(riverInput{number: 5, use: true})
	if g.swing != nil || hits() != 3 {
		t.Fatal("reselecting tool left a stale swing")
	}
	if g.tool != r.Clear { // Also test this after the bare-hand hotbar PR lands.
		step(riverInput{number: 5})
	}
	step(riverInput{use: true})
	for range poseTicks {
		step(riverInput{})
	}
	if hits() != 2 || len(g.effects) != 1 || !strings.Contains(g.riverHUDText(false), "Còn 2") {
		t.Fatal("missing damage or feedback", g.riverHUDText(false))
	}
	for range 30 {
		step(riverInput{down: true})
	}
	if hits() != 2 {
		t.Fatal("held action carried through completed swing")
	}
	step(riverInput{use: true})
	for range 6 * poseTicks {
		step(riverInput{})
	}
	if hits() != 1 {
		t.Fatal("second mining swing missed")
	}
	step(riverInput{use: true})
	s.Economy.Bag = map[r.FarmItem]int{r.RationItem: r.BagSlots * r.StackLimit}
	for range 6 * poseTicks {
		step(riverInput{})
	}
	if hits() != 1 || s.Economy.TransactionSeq != 0 || !strings.Contains(g.riverHUDText(false), "Túi đầy") {
		t.Fatal("full at impact accepted or lacked feedback", g.riverHUDText(false))
	}
	s.Economy.Bag[r.RationItem] -= r.StackLimit
	step(riverInput{use: true})
	for range 6 * poseTicks {
		step(riverInput{})
	}
	if hits() != 0 || s.Economy.TransactionSeq != 1 || s.BagQty(r.OreItem) != 2 || s.Wood != 12 || !strings.Contains(g.riverHUDText(false), "Đã nhặt 2") {
		t.Fatal("resource reward not exactly once in real input path")
	}
}

func TestSurfaceMiningRejectsDifferentAimWithoutLegacyFallback(t *testing.T) {
	s := r.New()
	p := r.At(64, 98)
	s.Player = p.Add(1, 0).Center()
	g := &riverGame{s: s, dir: r.At(-1, 0), tool: r.Clear, moving: -1}
	if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	for _, o := range s.Objects {
		if o.Kind == r.Rock {
			g.aim = o.Foot
			break
		}
	}
	old := g.aim
	for range poseTicks {
		if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := s.SurfaceResourceAt(p); n.Remaining != 3 || s.Index(old) < 0 || s.Wood != 12 || len(g.effects) != 0 {
		t.Fatal("stale aim fell through")
	}
}

func TestSurfaceArtUsesVerifiedNativeFrames(t *testing.T) {
	reg, err := rc.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	sources, err := riverRenderSources(reg)
	if err != nil {
		t.Fatal(err)
	}
	const icons = "Icons/No Outline/Resources_Icons_NO_Outline.png"
	expected := map[string]artSource{
		surfaceStoneArt:  {surfaceStoneArt, "Outdoor decoration/Ores.png", 0, 0, 16, 16},
		surfaceOreArt:    {surfaceOreArt, "Outdoor decoration/Ores.png", 0, 16, 16, 16},
		surfaceStoneIcon: {surfaceStoneIcon, icons, 0, 80, 16, 16},
		surfaceOreIcon:   {surfaceOreIcon, icons, 0, 16, 16, 16},
	}
	for _, src := range sources {
		if want, ok := expected[src.key]; ok {
			if src != want {
				t.Fatalf("art changed: %+v want %+v", src, want)
			}
			delete(expected, src.key)
		}
	}
	if len(expected) != 0 || surfaceRockArt(r.StoneItem) != surfaceStoneArt ||
		surfaceRockArt(r.OreItem) != surfaceOreArt || surfaceRockArt(r.EggItem) != "" {
		t.Fatal("missing frame or unexpected art dispatch", expected)
	}
	legacy := r.ObjectSpecFor(r.Rock).Sprite
	for _, src := range sources {
		if src.key == legacy {
			want := artSource{legacy, "Outdoor decoration/Outdoor_Decor.png", 48, 96, 16, 16}
			if src != want {
				t.Fatalf("legacy Rock art changed: %+v want %+v", src, want)
			}
			return
		}
	}
	t.Fatal("legacy Rock frame missing")
}
