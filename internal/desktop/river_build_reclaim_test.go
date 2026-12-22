package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverReclaimNaturalUsesCorrectToolAndDoesNotPlaceSameFrame(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverReclaim("reclaim-weeds"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(g.msg, "dùng Dọn") || g.swing != nil || len(g.effects) != 0 {
		t.Fatal("blocked reclaim should explain the right tool without starting an action", g.msg)
	}
	weedID := g.aim
	g.build, g.tool = false, r.Clear
	wood, ration := g.s.Wood, g.s.BagQty(r.RationItem)
	if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.swing == nil {
		t.Fatal("ordinary Clear should start the animated action")
	}
	for range poseTicks {
		if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	if g.s.Index(weedID) >= 0 || g.s.Wood != wood+2 || g.s.BagQty(r.RationItem) != ration+1 {
		t.Fatal("ordinary Clear did not produce exact natural yield")
	}
}

func TestRiverReclaimDecorDoesNotPlaceOnSimultaneousConfirm(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverReclaim("reclaim-decor"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(g.msg, "về kho xây dựng") || !g.build || g.s.Index(g.aim) >= 0 || g.problem != "" {
		t.Fatal("expected a returned decoration and a noncommitting valid preview", g.msg, g.problem)
	}
}

func TestRiverReclaimLegacyPathRequiresMatchingFreshConfirmation(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverReclaim("reclaim-path"); err != nil {
		t.Fatal(err)
	}
	path, dir := g.aim, g.dir
	if !strings.Contains(g.msg, "Không thể đặt lại") {
		t.Fatal("must explain this irreversible old-path action")
	}
	press := riverInput{padDpad: riverPadDown, use: true}
	if err := g.stepRiver(riverInput{cancel: true}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	g.build = true
	if err := g.stepRiver(press, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.s.Index(path) < 0 {
		t.Fatal("Esc did not disarm a path removal")
	}
	g.dir = r.At(1, 0)
	if err := g.stepRiver(press, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	g.dir = dir
	if err := g.stepRiver(press, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.s.Index(path) < 0 {
		t.Fatal("reclaiming a different tile did not disarm a path removal")
	}
	g.frame = g.pathReclaim.until
	if err := g.stepRiver(press, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.s.Index(path) < 0 {
		t.Fatal("expired confirmation removed the path")
	}
	if err := g.stepRiver(press, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.s.Index(path) >= 0 || g.s.Stock[r.Path] != 17 || g.pathReclaim.until != 0 {
		t.Fatal("confirmed path did not retire safely")
	}
}

func TestRiverReclaimLegacyPathAllowsMouseOnlyConfirmation(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverReclaim("reclaim-path"); err != nil {
		t.Fatal(err)
	}
	path := g.aim
	g.pathReclaim = riverPathReclaim{}
	g.inputHints.pad = false
	var bx, by int
	found := false
	for _, c := range g.controlsHUD() {
		if c.id == rhRemove {
			bx, by, found = c.b.x+c.b.w/2, c.b.y+c.b.h/2, true
			break
		}
	}
	if !found {
		t.Fatal("missing Reclaim mouse button")
	}
	cam := g.cameraPixels()
	p := path.Center()
	px, py := int(2*p.X)-cam.x, int(2*p.Y)-cam.y
	if g.hitHUD(px, py) != 0 {
		t.Fatal("fixture path under HUD", px, py)
	}
	tap := func(x, y int) {
		t.Helper()
		for _, down := range []bool{true, false} {
			in := riverInput{}
			over, _ := g.routeMouse(&in, x, y, down, down, !down)
			g.routeRiverAim(in, x, y, over, down, down, false)
			if err := g.stepRiver(in, x, y, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	tap(bx, by)
	tap(px, py)
	if g.s.Index(path) < 0 || g.pathReclaim.until == 0 {
		t.Fatal("mouse first reclaim must ask before removing the old path")
	}
	tap(bx, by)
	tap(px, py)
	if g.s.Index(path) >= 0 || g.s.Stock[r.Path] != 17 || g.pathReclaim.until != 0 {
		t.Fatal("explicit mouse re-arming and same tile did not retire the path")
	}
}
