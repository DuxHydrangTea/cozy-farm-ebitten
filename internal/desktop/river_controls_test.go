package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestRiverDockCommands(t *testing.T) {
	g := riverGame{s: r.New(), moving: -1, dir: r.At(1, 0), kind: r.Fence}
	click := func(x, y int) (riverInput, int) {
		t.Helper()
		var in riverInput
		over, _ := g.routeMouse(&in, x, y, true, true, false)
		if !over || in.use || in.down {
			t.Fatal("press leaked into world", x, y)
		}
		_, cmd := g.routeMouse(&in, x, y, false, false, true)
		if in.use || in.down {
			t.Fatal("release used tool")
		}
		return in, cmd
	}
	g.emptyRiverHand() // No initial slot to toggle off in this selection test.
	for _, c := range g.controlsHUD() {
		in, id := click(c.b.x+9, c.b.y+9)
		if id != c.id {
			t.Fatal(id, c)
		}
		switch id {
		case rhBuild:
			if !in.build {
				t.Fatal(id)
			}
		case rhAct:
			if !in.act {
				t.Fatal(id)
			}
		case rhUpgrade:
			coins := g.s.Coins
			g.stepRiver(in, 0, 0, false)
			if g.s.Coins != coins-25 {
				t.Fatal("upgrade")
			}
		case rhHelp, rhSave, rhInventory, rhFarm, rhMap, rhCrop, 6, 7, 8:
		default:
			g.stepRiver(in, 0, 0, false)
			if int(g.tool) != id-1 || g.held != 0 {
				t.Fatal("tool", id)
			}
		}
	}
	g.build = true
	_, id := click(48, 162)
	if id != rhRow || g.kind != r.Buildable[0] {
		t.Fatal("catalog")
	}
	for _, c := range g.controlsHUD() {
		in, id := click(c.b.x+7, c.b.y+8)
		if id != c.id || id == rhBuy && !in.buy || id == rhCraft && !in.craft {
			t.Fatal(c)
		}
		if id == rhMove || id == rhRemove {
			var world riverInput
			g.routeMouse(&world, 640, 360, true, true, false)
			if world.use || world.move != (id == rhMove) || world.remove != (id == rhRemove) {
				t.Fatal("armed action", id)
			}
			g.routeMouse(&world, 640, 360, false, false, true)
		}
	}
	g.help = true
	if _, id := click(900, 580); id != rhHelp {
		t.Fatal("back")
	}
	if _, id := click(180, 650); id != 0 {
		t.Fatal("modal leak")
	}
}
func TestRiverDockDrag(t *testing.T) {
	g := riverGame{s: r.New(), moving: -1}
	var in riverInput
	g.routeMouse(&in, 150, 640, true, true, false)
	g.routeMouse(&in, 640, 360, false, true, false)
	g.routeMouse(&in, 640, 360, false, false, true)
	if in.use || in.down || in.number != 0 {
		t.Fatal("drag out")
	}
	g.routeMouse(&in, 640, 360, true, true, false)
	if !in.use || !in.down {
		t.Fatal("world press lost")
	}
	g.held = 40
	in = riverInput{}
	g.routeMouse(&in, 150, 640, false, false, true)
	if g.held != 0 || in.number != 0 || in.use {
		t.Fatal("drag in")
	}
}
