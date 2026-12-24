package desktop

import (
	"cozyfarm.local/golang/internal/actors"
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestRiverActions(t *testing.T) {
	s := r.New()
	g := riverGame{s: s, dir: r.At(1, 0), moving: -1, tool: r.Pour}
	s.Player = r.At(58, 95).Center()
	s.Level = 2
	step := func(in riverInput) {
		t.Helper()
		if err := g.stepRiver(in, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	step(riverInput{use: true, down: true})
	for range 50 {
		step(riverInput{down: true})
	}
	if g.charge() != 2 {
		t.Fatal(g.charge())
	}
	step(riverInput{cancel: true, down: true})
	step(riverInput{})
	if s.Can != 20 || g.held != 0 {
		t.Fatal("cancel")
	}
	step(riverInput{use: true, down: true})
	step(riverInput{})
	if g.swing == nil || s.Can != 20 {
		t.Fatal("watering must wait for contact")
	}
	for range 6 * poseTicks {
		step(riverInput{})
	}
	if s.Can != 19 {
		t.Fatal("tap")
	}
	s.Player = s.Objects[0].Door().Center()
	g.dir = r.At(-1, 0)
	step(riverInput{build: true})
	step(riverInput{move: true})
	if g.moving != 0 {
		t.Fatal("pick up house")
	}
	old := s.Objects[0].Foot
	step(riverInput{dx: 1})
	step(riverInput{cancel: true})
	if g.moving != -1 || s.Objects[0].Foot != old {
		t.Fatal("cancel relocation")
	}
	for _, p := range []r.Cell{r.At(0, 0), r.At(0, 199), r.At(127, 0), r.At(127, 199)} {
		s.Player = p.Center()
		cam := g.cameraPixels()
		x, y := cam.x, cam.y
		if x < 0 || x > 5120 || y < 0 || y > 3376 {
			t.Fatal(x, y)
		}
	}
}

func TestRiverPlayerPixelAndGait(t *testing.T) {
	for _, in := range []riverInput{{dx: 1}, {dx: -1}, {dy: 1}, {dy: -1}, {dx: 1, dy: 1}} {
		for _, run := range []bool{false, true} {
			s := r.New()
			g := riverGame{s: s, moving: -1}
			s.Player = r.At(72, 92).Center()
			for n := 0; n < 24; n++ {
				g.stepRiver(in, 0, 0, run)
				cam := g.cameraPixels()
				if absRiver(cam.px-cam.x-640) > 28 || absRiver(cam.py-cam.y-360) > 28 {
					t.Fatalf("foot drift at tick %d: %d %d", n, cam.px-cam.x, cam.py-cam.y)
				}
			}
		}
	}
	s := r.New()
	g := riverGame{s: s, moving: -1}
	// Start on the southbound road, away from the fenced garden.
	s.Player = r.At(54, 92).Center()
	for n := 1; n <= 72; n++ {
		g.stepRiver(riverInput{dy: 1}, 0, 0, false)
		if !g.walk || int(g.playerTime()*9)%6 != (2+max(0, n-2)/6)%6 {
			t.Fatalf("tick %d time %f", n, g.playerTime())
		}
	}
	s.Player = s.Objects[0].Door().Center()
	for range 16 { // include the 2px strip now freed in front of the house
		g.stepRiver(riverInput{dy: -1}, 0, 0, false)
	}
	if g.walk || g.stride != 0 {
		t.Fatal("walking against a wall")
	}
	g.stepRiver(riverInput{dy: 1}, 0, 0, false)
	if !g.walk || int(g.playerTime()*9) != 2 {
		t.Fatal("first contact pose")
	}
}

func TestRiverSwing(t *testing.T) {
	s := r.New()
	g := riverGame{s: s, moving: -1, dir: r.At(1, 0), tool: r.Hoe}
	s.Player = r.At(58, 95).Center()
	p := r.At(59, 95)
	s.Use(r.Clear, p, g.dir, 0)
	step := func(in riverInput) {
		t.Helper()
		if err := g.stepRiver(in, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	step(riverInput{use: true})
	if g.swing == nil || g.swing.action != actors.Till {
		t.Fatal("no hoe animation")
	}
	step(riverInput{cancel: true})
	if _, ok := s.Fields[p.ID()]; ok || g.swing != nil {
		t.Fatal("cancel before contact")
	}
	step(riverInput{use: true})
	for i := 1; i <= 6*poseTicks; i++ {
		step(riverInput{})
		if f, exists := s.Fields[p.ID()]; exists != (i >= poseTicks) || f.Bare {
			t.Fatal("incorrect hoe impact", i)
		}
	}
	if g.swing != nil {
		t.Fatal("swing did not end")
	}
	g.tool = r.Clear
	for kind, want := range map[r.Kind]actors.Action{r.Oak: actors.Chop, r.Rock: actors.Mine} {
		found := false
		for _, o := range s.Objects {
			if o.Kind == kind {
				g.aim = o.Foot
				if a, ok := g.toolAction(); !ok || a != want {
					t.Fatal("wrong tool", kind, a)
				}
				found = true
				break
			}
		}
		if !found {
			t.Fatal("missing fixture", kind)
		}
	}
}

func TestRiverCropGestures(t *testing.T) {
	s := r.New()
	s.Player = r.At(58, 95).Center()
	g := riverGame{s: s, moving: -1, dir: r.At(1, 0)}
	p := r.At(59, 95)
	step := func(in riverInput) {
		t.Helper()
		if err := g.stepRiver(in, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		tool   r.Tool
		action actors.Action
		impact int
	}{{r.Sow, actors.Sow, seedLanding}, {r.Reap, actors.Harvest, 2 * poseTicks}} {
		g.tool = tc.tool
		if tc.tool == r.Reap {
			f := s.Fields[p.ID()]
			f.Growth = 1
			s.Fields[p.ID()] = f
		}
		before := s.Fields[p.ID()]
		coins, harvest := s.Coins, s.Harvest
		step(riverInput{use: true})
		if g.swing == nil || g.swing.action != tc.action {
			t.Fatalf("missing gesture %v", tc.tool)
		}
		for i := 1; i < tc.impact; i++ {
			step(riverInput{})
		}
		step(riverInput{cancel: true})
		if g.swing != nil || s.Fields[p.ID()] != before || s.Coins != coins || s.Harvest != harvest {
			t.Fatal("cancel before contact")
		}
		step(riverInput{use: true})
		for i := 1; i <= 6*poseTicks; i++ {
			step(riverInput{})
			if got := s.Fields[p.ID()].Planted; got != (before.Planted != (i >= tc.impact)) {
				t.Fatalf("tool %v tick %d planted %t", tc.tool, i, got)
			}
		}
		if tc.tool == r.Reap && (s.Harvest != harvest+1 || s.Coins != coins || s.BagQty(r.ProduceItem(r.CropWheat)) != 1) {
			t.Fatal("reward must happen once")
		}
		step(riverInput{use: true})
		if g.swing != nil {
			t.Fatal("invalid repeat")
		}
	}
}

func TestFieldEffects(t *testing.T) {
	s := r.New()
	g := riverGame{s: s, tool: r.Pour, dir: r.At(1, 0), aim: r.At(59, 95)}
	s.Level = 2
	s.Can = 4
	s.Player = r.At(58, 95).Center()
	s.Fields[g.aim.ID()] = r.Plot{Moist: 100}
	g.applyTool(2)
	if len(g.effects) != 4 || s.Can != 0 {
		t.Fatal("water budget")
	}
	for _, fx := range g.effects {
		if fx.cell == g.aim || fx.tool != r.Pour || s.Fields[fx.cell.ID()].Moist != 100 {
			t.Fatalf("wrong splash %+v", fx)
		}
	}
	g.applyTool(2)
	if len(g.effects) != 4 {
		t.Fatal("empty can emitted splashes")
	}
	for range 16 {
		g.advanceEffects()
	}
	if len(g.effects) != 0 {
		t.Fatal("expired splash")
	}
	g.tool = r.Sow
	g.applyTool(0)
	p := g.aim
	g.aim = p.Add(0, 1)
	if len(g.effects) != 1 || !g.effects[0].wet {
		t.Fatal("missing moist soil burst")
	}
	for i := 0; i <= 24; i++ {
		h, _ := g.cropPose(p)
		if i < 3 && h != 0 || i == 8 && (h <= 0 || h >= 1) || i == 15 && h <= 1 || i == 24 && h != 1 {
			t.Fatal(i, h)
		}
		if other, _ := g.cropPose(g.aim); other != 1 {
			t.Fatal("sprout followed cursor")
		}
		g.advanceEffects()
	}
	if len(g.effects) != 0 {
		t.Fatal("expired sprout")
	}
}

func TestClearEffectSnapshot(t *testing.T) {
	for _, kind := range []r.Kind{r.Oak, r.Spruce, r.Birch, r.Rock} {
		s := r.New()
		g := riverGame{s: s, tool: r.Clear, dir: r.At(1, 0)}
		for _, o := range s.Objects {
			if o.Kind == kind {
				s.Player = o.Door().Center()
				for i := 0; i < o.RemainingStrikes()-1; i++ {
					s.Use(r.Clear, o.Foot, g.dir, 0)
				}
				g.aim = o.Foot
				g.applyTool(0)
				break
			}
		}
		if len(g.effects) != 1 || g.effects[0].kind != kind || s.Index(g.aim) >= 0 {
			t.Fatal("lost struck object", kind)
		}
		for range 36 {
			g.advanceEffects()
		}
		if len(g.effects) > 0 {
			t.Fatal("effect persisted", kind)
		}
	}
}

func TestPenPerimeterOnlyOpensAtFront(t *testing.T) {
	for _, kind := range []r.Kind{r.Barn, r.Coop} {
		o := r.Object{Kind: kind, Foot: r.At(65, 80)}
		spec := r.Catalog[kind]
		count := 0
		for p := range o.Cells {
			_, rail := penRail(o, p)
			edge := false
			for _, d := range []r.Cell{r.At(-1, 0), r.At(1, 0), r.At(0, -1), r.At(0, 1)} {
				if !o.Covers(p.Add(d.Row, d.Col)) {
					edge = true
				}
			}
			if rail != (edge && p != o.Foot) {
				t.Fatalf("pen %v at %v rail=%v", kind, p, rail)
			}
			if rail {
				count++
			}
		}
		if count != 2*(spec.Width+spec.Depth)-5 {
			t.Fatal(kind, count)
		}
		if (o.Foot.Row-spec.Depth+2)*r.Tile >= groundY(o) {
			t.Fatal("rear fence must draw behind building")
		}
	}
}

func TestRiverDiagonalCamera(t *testing.T) {
	for _, run := range []bool{false, true} {
		lo := 2
		if run {
			lo = 4
		}
		for _, dx := range []int{-1, 1} {
			for _, dy := range []int{-1, 1} {
				g := riverGame{s: r.New(), moving: -1}
				// Isolate travel from tree and building collisions.
				g.s = &r.State{Player: r.At(74, 92).Center()}
				g.s.Player.X += 0.3
				g.s.Player.Y += 0.8
				prev := g.cameraPixels()
				for tick := 0; tick < 120; tick++ {
					g.stepRiver(riverInput{dx: float64(dx), dy: float64(dy)}, 0, 0, run)
					cam := g.cameraPixels()
					x, y := (cam.x-prev.x)*dx, (cam.y-prev.y)*dy
					if x < 0 || y < 0 || x > lo+1 || y > lo+1 || tick >= 40 && (x < lo || y < lo) {
						t.Fatalf("tick %d run=%t delta=(%d,%d)", tick, run, x, y)
					}
					if absRiver(cam.px-cam.x-640) > 28 || absRiver(cam.py-cam.y-360) > 28 {
						t.Fatal("unstable player anchor")
					}
					p := r.Locate(g.s.Player)
					sx, sy := p.Col*32-cam.x, p.Row*32-cam.y
					if r.Locate(cam.worldAt(sx, sy)) != p || r.Locate(cam.worldAt(sx-1, sy-1)) != p.Add(-1, -1) {
						t.Fatal("pointer/overlay mismatch")
					}
					prev = cam
				}
			}
		}
	}
}
