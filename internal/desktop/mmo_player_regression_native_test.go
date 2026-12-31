//go:build !js

package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func TestMMOPlayerPhysicalDirections(t *testing.T) {
	g := mmoShell{
		mmoWorldView: mmoWorldView{preview: &riverGame{s: &r.State{}}},
	}
	g.controls.focused = true
	g.controls.stick.dy = 1
	keys := [...]e.Key{e.KeyW, e.KeyS, e.KeyA, e.KeyD, e.KeyArrowUp, e.KeyArrowDown, e.KeyArrowLeft, e.KeyArrowRight}
	for mask := 0; mask < 256; mask++ {
		for i, k := range keys {
			g.controls.keys[k].held = mask&(1<<i) != 0
		}
		want := mmoAxisDirection(mask&17 != 0, mask&34 != 0, mask&68 != 0, mask&136 != 0)
		if g.farmInputDirection() != want || g.townDirection() != want || g.mmoMovementInputDown() != (mask != 0) {
			t.Fatalf("keyboard mask %x", mask)
		}
		if want == protocol.DirectionStop {
			want = protocol.DirectionDown
		}
		if g.indoorDirection() != want {
			t.Fatalf("indoor mask %x", mask)
		}
	}
}

func TestMMOPlayerFarmReleaseOrder(t *testing.T) {
	g := mmoShell{
		mmoWorldView:        mmoWorldView{preview: &riverGame{s: &r.State{}}},
		mmoPlayerController: mmoPlayerController{farmNeutral: true},
	}
	g.controls.focused = true
	g.farmMap.phase = mapPhaseOpen
	g.farmInputDirection()
	if !g.farmNeutral {
		t.Fatal("map released input")
	}
	g.farmMap.phase = ""
	g.controls.stick.dx = 1
	g.farmInputDirection()
	if !g.farmNeutral {
		t.Fatal("stick released input")
	}
	g.controls.stick.dx = 0
	if g.farmInputDirection() != protocol.DirectionStop || g.farmNeutral {
		t.Fatal("physical release")
	}
	g.controls.keys[e.KeyD].held = true
	if g.farmInputDirection() != protocol.DirectionRight {
		t.Fatal("lost first fresh direction")
	}
}

func TestMMOPlayerFarmInterruptions(t *testing.T) {
	g := mmoShell{
		mmoWorldView: mmoWorldView{preview: &riverGame{s: &r.State{}}},
	}
	g.controls.focused = true
	g.controls.keys[e.KeyA].held = true
	step := func(want playerAction) {
		t.Helper()
		g.frame++
		d := g.farmInputDirection()
		if g.player.current != (playerState{locationFarm, want}) || (d == protocol.DirectionLeft) != (want == playerMoving) {
			t.Fatalf("got %+v direction %v", g.player, d)
		}
	}
	step(playerMoving)
	g.fishing.open = true
	step(playerFishing)
	g.fishing.open = false
	g.shipping.open = true
	step(playerLocked)
	g.shipping.open = false
	step(playerMoving)
	g.controls.focused = false
	step(playerLocked)
	g.controls.focused = true
	g.farmNeutral = true
	step(playerLocked)
	g.controls.keys[e.KeyA].held = false
	step(playerLocked)
	g.controls.keys[e.KeyA].held = true
	step(playerMoving)
	g.resetSession()
	if g.player != (playerFSM{}) {
		t.Fatal("logout leaked state")
	}
}

func TestMMOPlayerTownNeutral(t *testing.T) {
	var g mmoShell
	g.town.mode = "town"
	const right = protocol.DirectionRight
	const stop = protocol.DirectionStop
	for n, c := range []struct {
		physical         protocol.Direction
		focused, blocked bool
		want             playerAction
		neutral          bool
	}{
		{right, true, false, playerMoving, false},
		{right, false, false, playerLocked, true},
		{right, true, false, playerLocked, true},
		{stop, true, false, playerLocked, false},
		{right, true, false, playerMoving, false},
		{stop, true, true, playerLocked, true},
		{right, true, false, playerLocked, true},
		{stop, true, false, playerLocked, false},
		{stop, true, false, playerIdle, false},
	} {
		g.frame++
		got := g.stepTownPlayer(c.physical, c.focused, c.blocked)
		if g.player.current != (playerState{locationTown, c.want}) || g.town.requireNeutral != c.neutral || (got == right) != (c.want == playerMoving) {
			t.Fatalf("step %d: state=%+v neutral=%v direction=%s", n, g.player, g.town.requireNeutral, got)
		}
	}
	g.town.mode = "leaving"
	if g.stepTownPlayer(right, true, false) != stop || g.player.current.location != locationTransition {
		t.Fatal("motion leaked into handoff")
	}
}

func TestMMOPlayerIndoorStopWitness(t *testing.T) {
	const stop = protocol.DirectionStop
	const move = protocol.DirectionDownLeft
	for _, ready := range []bool{false, true} {
		for _, busy := range []bool{false, true} {
			for _, neutral := range []bool{false, true} {
				for _, input := range []protocol.Direction{stop, move} {
					var g mmoShell
					g.indoor.mode = "room"
					g.indoor.neutral = neutral
					actual, confirm := g.stepIndoorPlayer(input, ready, busy)
					want := input
					if !ready || busy || neutral {
						want = stop
					}
					if actual != want || confirm != (ready && !busy && input == stop) || g.indoor.neutral != (neutral || !ready || busy) {
						t.Fatalf("ready=%v busy=%v neutral=%v input=%v -> %v confirm=%v latch=%v", ready, busy, neutral, input, actual, confirm, g.indoor.neutral)
					}
					if g.indoor.neutral && g.player.current.action != playerLocked {
						t.Fatal("unconfirmed release unlocked player")
					}
				}
			}
		}
	}
}

func TestMMOPlayerInactiveSceneCannotGrantMovement(t *testing.T) {
	for _, mode := range []string{"joining", "town", "leaving", "recover_leave"} {
		t.Run(mode, func(t *testing.T) {
			g := mmoShell{
				mmoWorldView: mmoWorldView{preview: &riverGame{s: &r.State{}}},
			}
			g.controls.focused = true
			g.controls.keys[e.KeyD].held = true
			g.town.mode = mode
			if got := g.farmInputDirection(); got != protocol.DirectionStop || g.player.current != (playerState{g.location(), playerLocked}) {
				t.Fatalf("inactive farm granted %v in %s: %+v", got, mode, g.player.current)
			}
			g.controls.keys[e.KeyD].held = false
			g.farmNeutral = true
			g.farmInputDirection()
			if !g.farmNeutral {
				t.Fatal("inactive farm consumed neutral")
			}
		})
	}
}

func TestMMOPlayerProbePreservesNeutral(t *testing.T) {
	g := mmoShell{
		mmoWorldView:        mmoWorldView{preview: &riverGame{s: &r.State{}}},
		mmoPlayerController: mmoPlayerController{farmNeutral: true},
	}
	g.controls.focused = true
	probe := g.player
	if g.applyFarmInput(&probe) != protocol.DirectionStop || !g.farmNeutral {
		t.Fatal("refill query released the farm latch")
	}
	if g.farmInputDirection() != protocol.DirectionStop || g.farmNeutral {
		t.Fatal("movement did not process physical release")
	}
}

func TestMMOPlayerTownHandoffPreservesNeutral(t *testing.T) {
	var g mmoShell
	g.town.mode = "joining"
	g.town.requireNeutral = true
	g.stepTownPlayer(protocol.DirectionStop, true, false)
	g.town.mode = "town"
	if got := g.stepTownPlayer(protocol.DirectionRight, true, false); got != protocol.DirectionStop || !g.town.requireNeutral {
		t.Fatal("inactive Town consumed neutral before join")
	}
}
