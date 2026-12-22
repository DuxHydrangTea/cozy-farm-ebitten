package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverBuildingReturnMouseRepaysNoCoinsAndAllowsFreshPlace(t *testing.T) {
	for _, stage := range []string{"building-return-review", "building-return-stock", "building-return-replace"} {
		t.Run(stage, func(t *testing.T) {
			g := farmCheckGame()
			if err := g.prepareRiverBuildingReturn(stage); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRiverBuildingReturnRevalidatesFreshKeyboardAndPadTarget(t *testing.T) {
	for _, input := range []riverInput{{remove: true, use: true}, {padDpad: riverPadDown, use: true}} {
		g := farmCheckGame()
		if err := g.prepareRiverBuildingReturn("building-return-placed"); err != nil {
			t.Fatal(err)
		}
		g.pointer = false
		g.inputHints.pad = input.padDpad != 0
		p := r.At(57, 90)
		g.dir = r.At(-1, 0)
		step := func() {
			t.Helper()
			if err := g.stepRiver(input, 0, 0, false); err != nil {
				t.Fatal(err)
			}
		}
		step()
		if g.buildingReturn.until == 0 || !strings.Contains(g.riverBuildingReturnPrompt(), "trống") || g.s.Index(p) < 0 {
			t.Fatal("first request did not ask", g.msg)
		}
		step()
		if g.s.Index(p) < 0 {
			t.Fatal("same-frame duplicate is not a second gesture")
		}
		g.advanceRiverFrame()
		step()
		if g.s.Index(p) >= 0 || g.s.Stock[r.Stall] != 1 || g.s.Coins != 50 || g.buildingReturn.until != 0 {
			t.Fatal("fresh second press did not return exactly one without same-frame placing", g.msg)
		}
	}
}

func TestRiverBuildingReturnDisarmsAndNeverReusesOtherTileIntent(t *testing.T) {
	for _, change := range []string{"movement", "moving building", "modal", "expired", "different footprint cell", "loaded"} {
		t.Run(change, func(t *testing.T) {
			g := farmCheckGame()
			if err := g.prepareRiverBuildingReturn("building-return-placed"); err != nil {
				t.Fatal(err)
			}
			p := r.At(57, 90)
			g.pointer = false
			g.dir = r.At(-1, 0)
			update := func(in riverInput, x, y int) {
				t.Helper()
				g.advanceRiverFrame()
				if err := g.stepRiver(in, x, y, false); err != nil {
					t.Fatal(err)
				}
			}
			update(riverInput{remove: true}, 0, 0)
			if g.buildingReturn.until == 0 {
				t.Fatal("missing initial quote")
			}
			switch change {
			case "movement":
				start := g.s.Player
				update(riverInput{dx: 1}, 0, 0)
				g.s.Player, g.dir = start, r.At(-1, 0)
			case "moving building":
				g.moving = g.s.Index(p)
				update(riverInput{}, 0, 0)
				g.moving = -1
			case "modal":
				g.riverHelpFrame(true, false)
				g.riverHelpFrame(true, false)
			case "expired":
				g.frame = g.buildingReturn.until
			case "different footprint cell":
				alt := p.Add(0, 1)
				if g.s.Index(alt) != g.s.Index(p) {
					t.Fatal("adjacent cell not same footprint")
				}
				g.pointer = true
				x, y := riverBuildingReturnQATile(g, alt)
				update(riverInput{remove: true}, x, y)
				if g.buildingReturn.aim != alt || g.s.Index(p) < 0 {
					t.Fatal("another footprint cell may only start its own quote")
				}
				g.pointer = false
				g.dir = r.At(-1, 0)
			case "loaded":
				g.s.Objects[g.s.Index(p)].Stored = 3
				if g.riverBuildingReturnPending() {
					t.Fatal("loaded object still marked as a return target")
				}
			}
			if change != "different footprint cell" && g.riverBuildingReturnPrompt() != "" {
				t.Fatal("cancelled, expired, or occupied target kept a stale prompt")
			}
			update(riverInput{remove: true, use: true}, 0, 0)
			if g.s.Index(p) < 0 || g.s.Stock[r.Stall] != 0 || g.s.Coins != 50 {
				t.Fatal("invalid previous intent removed the existing building or changed stock", g.msg)
			}
			if change == "loaded" {
				if g.s.Objects[g.s.Index(p)].Stored != 3 || g.buildingReturn.until != 0 ||
					!strings.Contains(g.msg, "không còn trống") {
					t.Fatal("loaded confirmation lost payload or feedback", g.msg)
				}
			}
		})
	}
}
