package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestRiverCropInspectAimWithParkedMouse(t *testing.T) {
	for _, source := range []string{"keyboard", "controller"} {
		t.Run(source, func(t *testing.T) {
			g := farmCheckGame()
			q := r.At(59, 94)
			g.s.Player = q.Add(-1, 0).Center()
			g.dir = r.At(0, 1)
			if err := qaSow(g.s, q); err != nil {
				t.Fatal(err)
			}
			const x, y = 860, 634
			tick := func(in riverInput, px, py int) {
				t.Helper()
				over, _ := g.routeMouse(&in, px, py, false, false, false)
				g.hoveredHUD = g.hitHUD(px, py)
				g.routeRiverAim(in, px, py, over, false, false, false)
				if err := g.stepRiver(in, px, py, false); err != nil {
					t.Fatal(err)
				}
			}
			target := func() r.Cell {
				c := g.cameraPixels()
				return g.farmInspectTarget(c.x, c.y)
			}
			tick(riverInput{}, x, y)
			if g.hoveredHUD != rhAct || target().Valid() {
				t.Fatal("active cursor over the HUD must not inspect the crop")
			}

			in := riverInput{dy: 1}
			if source == "controller" {
				in = riverInput{}
				in.applyRiverStick(0, .62)
			}
			tick(in, x, y)
			if g.pointer || g.hoveredHUD != rhAct || target() != q {
				t.Fatalf("facing the planted cell with %s while the cursor is parked: got %v want %v", source, target(), q)
			}
			tick(riverInput{}, x, y)
			if target() != q {
				t.Fatal("idle tick reset keyboard/controller inspection")
			}
			tick(riverInput{}, x+1, y)
			if target().Valid() {
				t.Fatal("moving the mouse again over the HUD must reclaim inspection")
			}
			c := g.cameraPixels()
			tick(riverInput{}, q.Col*32-c.x+16, q.Row*32-c.y+16)
			if !g.pointer || target() != q {
				t.Fatal("ordinary mouse hover over the crop no longer inspects it")
			}
		})
	}
}

func TestRiverCropInspectAimPreservesActiveMouseGesture(t *testing.T) {
	g := farmCheckGame()
	g.aim = r.At(8, 5)
	g.hoveredHUD = rhAct
	g.routeRiverAim(riverInput{dx: 1, use: true}, 860, 634, true, true, true, false)
	if g.farmInspectTarget(0, 0).Valid() {
		t.Fatal("a movement key during the mouse gesture stole inspection")
	}
	g.routeRiverAim(riverInput{use: true}, 860, 634, true, false, false, false)
	if g.farmInspectTarget(0, 0) != g.aim {
		t.Fatal("a later non-mouse tool press must use the facing plot")
	}
}
