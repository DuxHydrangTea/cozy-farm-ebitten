//go:build !js

package desktop

import (
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestMMOPlayerLifecycle(t *testing.T) {
	var p playerFSM
	if p.output() != protocol.DirectionStop {
		t.Fatal("uninitialized motion")
	}
	p.grant(1, locationFarm, protocol.DirectionStop)
	p.grant(2, locationFarm, protocol.DirectionLeft)
	if p.grant(3, locationFarm, protocol.DirectionUpRight) != protocol.DirectionUpRight || p.EnteredTick != 2 || p.Previous.action != playerIdle {
		t.Fatal("turn restarted motion", p)
	}
	p.block(4, locationFarm, playerUsingTool)
	if p.direction != protocol.DirectionStop || p.Previous.action != playerMoving {
		t.Fatal("motion not retired", p)
	}
	if p.steer(5, protocol.DirectionRight) != protocol.DirectionStop || p.Current.action != playerUsingTool {
		t.Fatal("steering broke lock")
	}
	p.block(6, locationFarm, playerUsingTool)
	if p.EnteredTick != 4 || p.UpdatedTick != 6 {
		t.Fatal("tool restarted", p)
	}
	if p.grant(7, locationFarm, protocol.DirectionDown) != protocol.DirectionDown {
		t.Fatal("lost first permitted tick")
	}
	p.grant(8, locationTown, protocol.DirectionLeft)
	if p.EnteredTick != 8 || p.Previous.location != locationFarm || p.output() != protocol.DirectionLeft {
		t.Fatal("handoff", p)
	}
	p.grant(9, locationTransition, protocol.DirectionRight)
	if p.output() != protocol.DirectionStop || p.Current.action != playerLocked {
		t.Fatal("motion during handoff")
	}
}
func TestMMOPlayerActivityGuards(t *testing.T) {
	for _, loc := range []mmoLocation{locationTransition, locationFarm, locationTown, locationIndoor} {
		for _, a := range []playerAction{playerUsingTool, playerFishing, playerLocked} {
			var p playerFSM
			p.grant(1, loc, protocol.DirectionRight)
			p.block(2, loc, a)
			want := playerLocked
			if loc == locationFarm || (loc == locationTown && a == playerFishing) {
				want = a
			}
			if p.Current.action != want || p.steer(3, protocol.DirectionLeft) != protocol.DirectionStop {
				t.Fatalf("loc=%d action=%d fsm=%+v", loc, a, p)
			}
		}
	}
}

func TestMMOPlayerTickAcrossScenes(t *testing.T) {
	var g mmoShell
	g.auth.AccessToken = "fixture"
	g.controls.focused = true
	end := func(loc mmoLocation, action playerAction) {
		t.Helper()
		g.finishPlayerTick()
		if g.player.Current != (playerState{loc, action}) || g.player.UpdatedTick != g.frame {
			t.Fatalf("tick %d: %+v", g.frame, g.player)
		}
		if action != playerMoving && g.player.output() != protocol.DirectionStop {
			t.Fatal("stale direction")
		}
		g.frame++
	}
	g.frame = 1
	g.player.grant(g.frame, locationFarm, protocol.DirectionLeft)
	end(locationFarm, playerMoving)
	g.player.grant(g.frame, locationFarm, protocol.DirectionStop)
	g.cadence.visual = mmoCadenceVisual{id: "tool", start: time.Now()}
	end(locationFarm, playerUsingTool)
	g.cadence.visual = mmoCadenceVisual{}
	g.fishing.open = true
	end(locationFarm, playerFishing)
	g.fishing.open = false
	g.town.mode = "joining"
	end(locationTransition, playerLocked)
	g.town.mode = "town"
	g.stepTownPlayer(protocol.DirectionRight, true, false)
	end(locationTown, playerMoving)
	// A consumed tick with no movement callback must retire movement.
	end(locationTown, playerLocked)
	g.fishing.open = true
	end(locationTown, playerFishing)
	g.systemMenu.open = true
	end(locationTown, playerLocked)
	g.systemMenu.open = false
	g.fishing.open = false
	g.town.mode = "leaving"
	end(locationTransition, playerLocked)
	g.town.mode = ""
	g.indoor.mode = "entering"
	end(locationTransition, playerLocked)
	g.indoor.mode = "room"
	g.stepIndoorPlayer(protocol.DirectionDown, true, false)
	end(locationIndoor, playerMoving)
	g.recovery.active = true
	end(locationIndoor, playerLocked)
	g.recovery.active = false
	g.indoor.mode = ""
	g.player.grant(g.frame, locationFarm, protocol.DirectionUp)
	g.controls.focused = false
	end(locationFarm, playerLocked)
	g.auth.AccessToken = ""
	g.finishPlayerTick()
	if g.player != (playerFSM{}) {
		t.Fatal("old player survived session")
	}
}
