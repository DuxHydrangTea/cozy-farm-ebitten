package desktop

import (
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestRiverShiftedNoticeDoesNotArmHiddenGroundClick(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s, tool: r.Hoe, moving: -1, kind: r.Fence, dir: r.At(0, 1)}
	g.say("Native world notice")
	g.saveNotice.text, g.saveNotice.ticks = "Đã lưu", 100
	const y = 84
	found := false
	var x int
	var q r.Cell
	for row := 1; row <= 10 && !found; row++ {
		for col := 24; col < r.Cols-24 && !found; col++ {
			p := r.At(row, col)
			if !s.Walkable(p) {
				continue
			}
			s.Player = p.Center()
			g.follow.reset(s.Player)
			for mx := 355; mx < 925; mx += 4 {
				v := g.cameraPixels().worldAt(mx, y)
				if world.Dist2(v, s.Player) > 64*64 {
					continue
				}
				cell := r.Locate(v)
				if !s.CanCultivate(cell) {
					continue
				}
				x, q, found = mx, cell, true
				break
			}
		}
	}
	if !found {
		t.Fatal("no genuinely walkable atlas fixture at this camera edge")
	}
	g.aim = q
	layout := g.layoutRiverTopNotice(g.riverHUDText(g.riverHUDAimedVisitor()))
	if layout.worldY != 63 || layout.text == "" {
		t.Fatal("missing stacked world banner", layout)
	}
	var in riverInput
	over, cmd := g.routeMouse(&in, x, y, true, true, false)
	if !over || cmd != 0 || in.use || g.mouseWorld {
		t.Fatalf("rendered notice does not own reachable click %d,%d over physical tillable cell %v from %v; over=%t cmd=%d use=%t world-held=%t", x, y, q, r.Locate(s.Player), over, cmd, in.use, g.mouseWorld)
	}
}

func TestRiverTopNoticesOwnOnlyTheirRenderedSurfaces(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s, tool: r.Hoe, moving: -1, kind: r.Fence, dir: r.At(0, 1), aim: r.At(-1, -1)}
	g.saveNotice.text, g.saveNotice.ticks = "Đã lưu", 100
	// The top of the Save toast was previously outside the static world strip.
	if hit := g.hitHUD(640, 18); hit != -1 {
		t.Fatal("save banner was not a pointer surface", hit)
	}
	if hit := g.hitHUD(640, 84); hit != 0 {
		t.Fatal("absent stacked banner blocked the world", hit)
	}
	if hit := g.hitHUD(363, 18); hit != 0 {
		t.Fatal("outside toast blocked the world", hit)
	}
	g.say("World notice")
	if hit := g.hitHUD(640, 84); hit != -1 {
		t.Fatal("combined notice was not a pointer surface", hit)
	}
	if hit := g.hitHUD(640, 105); hit != 0 {
		t.Fatal("past world box bottom was blocked", hit)
	}
	var in riverInput
	if over, _ := g.routeMouse(&in, 640, 84, true, true, false); !over || in.use || in.down {
		t.Fatal("covered click reached ground")
	}
	g.saveNotice.ticks = 0
	in = riverInput{}
	if _, cmd := g.routeMouse(&in, 640, 84, false, false, true); cmd != 0 || in.use || in.down || g.mouseWorld {
		t.Fatal("a press on the notice leaked through after expiry")
	}
	in = riverInput{}
	if over, _ := g.routeMouse(&in, 640, 84, true, true, false); over || !in.use || !in.down {
		t.Fatal("the world remained disabled after expiry")
	}
	g.held = 1
	g.saveNotice.ticks = 100
	in = riverInput{}
	if over, _ := g.routeMouse(&in, 640, 84, false, true, false); !over || in.use || in.down || g.held != 0 || g.mouseWorld {
		t.Fatal("a new covering notice did not disarm a pending world hold")
	}
}
