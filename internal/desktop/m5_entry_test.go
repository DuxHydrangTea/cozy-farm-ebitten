package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"testing"
)

func TestWorldInventoryCalendarControlsDoNotStepFarm(t *testing.T) {
	for _, id := range []int{bagChip, calendarChip} {
		g := testDesktop()
		before := g.state
		r := g.systemChipBox(id)
		g.step(input{slot: -1, click: true, mouseHold: true, mx: r.x + 3, my: r.y + 3})
		if g.menu != playing {
			t.Fatal("button press opened page")
		}
		g.step(input{slot: -1, release: true, mx: r.x + 3, my: r.y + 3})
		expect := bagPanel
		if id == calendarChip {
			expect = planning
		}
		if g.menu != expect || g.state != before {
			t.Fatal("world chip", id, g.menu)
		}
	}
}
func TestChestPrepNeverBypassesPendingDeposit(t *testing.T) {
	g := testDesktop()
	g.state.Player = world.ChestPos
	g.state.Day = 2
	g.state.Inv = [farm.NumItems]int{}
	g.state.Inv[farm.Wheat] = 3
	g.step(input{slot: -1, openChest: true})
	neutralActivity(g)
	g.step(input{slot: -1, ok: true})
	if !g.activities.armed {
		t.Fatal("risky deposit not armed")
	}
	before := g.state
	g.step(input{slot: -1, openPrep: true})
	if g.menu != chest || g.state != before {
		t.Fatal("open prep during a pending review")
	}
	r := g.actRect(actPrep)
	g.step(input{slot: -1, mx: r.x + 4, my: r.y + 3, click: true, mouseHold: true})
	g.step(input{slot: -1, mx: r.x + 4, my: r.y + 3, release: true})
	if g.menu != chest || g.state != before {
		t.Fatal("pointer bypass")
	}
}
