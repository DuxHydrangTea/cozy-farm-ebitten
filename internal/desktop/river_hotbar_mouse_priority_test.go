package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverHotbarMousePriority(t *testing.T) {
	for _, tc := range []struct {
		name        string
		mouse, want int
		input       riverInput
		timing      string
	}{
		{"same-key-held", 1, 1, riverInput{number: 1}, "held"},
		{"different-key-held", 1, 4, riverInput{number: 4}, "held"},
		{"key-on-release", 1, 4, riverInput{number: 4}, "release"},
		{"key-on-press", 1, 1, riverInput{number: 1}, "press"},
		{"cycle-held", 4, 4, riverInput{cycle: 1}, "held"},
		{"cycle-on-release", 1, 4, riverInput{cycle: 1}, "release"},
		{"dpad-held", 6, 6, riverInput{padDpad: riverPadLeft}, "held"},
		{"dpad-on-release", 1, 6, riverInput{padDpad: riverPadLeft}, "release"},
		{"key-on-coalesced-click", 1, 4, riverInput{number: 4}, "both"},
		{"reverse-cycle-held", 2, 2, riverInput{cycle: -1}, "held"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := r.New()
			if !s.BuySeeds(r.CropTomato, 1) || s.SeedSlot(r.CropTomato) != 6 {
				t.Fatal("seed fixture")
			}
			g := &riverGame{s: s, tool: r.Pour, moving: -1, dir: r.At(0, 1)}
			var x, y int
			for _, c := range g.controlsHUD() {
				if c.id == tc.mouse {
					x, y = c.b.x+10, c.b.y+10
					break
				}
			}
			if g.hitHUD(x, y) != tc.mouse {
				t.Fatal("HUD fixture")
			}
			seq, can, links := s.Economy.TransactionSeq, s.Can, s.Hotbar
			seed := s.BagQty(r.SeedItem(r.CropTomato))
			frame := func(in riverInput, press, down, release bool, wantCmd int) {
				t.Helper()
				over, cmd := g.routeMouse(&in, x, y, press, down, release)
				if !over || in.use || in.down || g.mouseWorld {
					t.Fatalf("HUD leaked world action: %+v", in)
				}
				// Preserve a non-mouse selection even on the release frame; report its
				// result after stepRiver, without giving a stale click a second edge.
				if cmd != wantCmd {
					t.Errorf("HUD command=%d want %d", cmd, wantCmd)
				}
				if err := g.stepRiver(in, x, y, false); err != nil {
					t.Fatal(err)
				}
				if s.Economy.TransactionSeq != seq || s.Can != can || s.Hotbar != links || s.BagQty(r.SeedItem(r.CropTomato)) != seed || g.held != 0 || g.swing != nil {
					t.Fatal("selection mutated gameplay state")
				}
			}
			switch tc.timing {
			case "both":
				frame(tc.input, true, false, true, 0)
			case "press":
				frame(tc.input, true, true, false, 0)
				frame(riverInput{}, false, false, true, 0)
			case "held":
				frame(riverInput{}, true, true, false, 0)
				frame(tc.input, false, true, false, 0)
				frame(riverInput{}, false, false, true, 0)
			case "release":
				frame(riverInput{}, true, true, false, 0)
				frame(tc.input, false, false, true, 0)
			}
			if got := g.activeRiverHotbarSlot(); got != tc.want {
				t.Errorf("slot=%d want %d", got, tc.want)
			}
			// A fresh click after cancellation is still a single deliberate edge.
			frame(riverInput{}, true, true, false, 0)
			frame(riverInput{}, false, false, true, tc.mouse)
			want := tc.mouse
			if tc.want == tc.mouse {
				want = 0
			}
			if got := g.activeRiverHotbarSlot(); got != want {
				t.Errorf("fresh click slot=%d want %d", got, want)
			}
			frame(riverInput{}, false, false, true, 0)
			if got := g.activeRiverHotbarSlot(); got != want {
				t.Errorf("duplicate release slot=%d want %d", got, want)
			}
		})
	}
}

func TestRiverHotbarMouseDisarmPreservesDragOwnership(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input riverInput
	}{
		{"keyboard", riverInput{number: 4}},
		{"build", riverInput{build: true}},
		{"cancel", riverInput{cancel: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := r.New()
			g := &riverGame{s: s, tool: r.Pour, moving: -1, dir: r.At(0, 1)}
			if !s.BuySeeds(r.CropTomato, 1) || s.SeedSlot(r.CropTomato) != 6 {
				t.Fatal("seed fixture")
			}
			// Hold a quick seed slot, then leave the HUD with a conflicting input.
			in := riverInput{}
			g.routeMouse(&in, 500, 650, true, true, false)
			if g.pressedHUD != 6 || g.slotMouse.source != s {
				t.Fatal("press not bound")
			}
			in = tc.input
			over, cmd := g.routeMouse(&in, 640, 360, false, true, false)
			if !over || cmd != 0 || g.pressedHUD != 0 || g.slotMouse != (riverSlotPress{}) || g.mouseWorld || in.use || in.down {
				t.Fatalf("old drag not disarmed: %+v", in)
			}
			if err := g.stepRiver(in, 640, 360, false); err != nil {
				t.Fatal(err)
			}
			in = riverInput{}
			// Continue dragging in world, then release over a hotbar rect. Neither
			// edge may select a slot or use the world. A new press is required.
			g.routeMouse(&in, 640, 360, false, true, false)
			_, cmd = g.routeMouse(&in, 500, 650, false, false, true)
			if cmd != 0 || in.number != 0 || in.use || in.down || g.mouseWorld {
				t.Fatal("cancelled drag acted")
			}
			// A genuine next world press is not suppressed.
			if g.build {
				g.build = false
			}
			in = riverInput{}
			over, cmd = g.routeMouse(&in, 640, 360, true, true, false)
			if over || cmd != 0 || !in.use || !in.down || !g.mouseWorld {
				t.Fatal("fresh world gesture lost")
			}
		})
	}
}
