//go:build !js

package desktop

import (
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func TestMMOStateRecovery(t *testing.T) {
	var rec mmoAutoRecovery
	now := time.Unix(10, 0)
	if !rec.enter("farm", now) {
		t.Fatal("entry")
	}
	due := rec.next
	if rec.enter("farm", due) || rec.ready(now, false) || rec.ready(due, true) || !rec.ready(due, false) {
		t.Fatal("backoff")
	}
	if !rec.enter("indoor", due) || !rec.next.After(due) {
		t.Fatal("new recovery")
	}
}
func TestMMOStateMovement(t *testing.T) {
	g := mmoShell{
		mmoWorldView:        mmoWorldView{preview: &riverGame{s: &r.State{}}},
		mmoPlayerController: mmoPlayerController{farmNeutral: true},
	}
	g.controls.focused = true
	g.controls.keys[e.KeyW].held = true
	check := func(want playerAction) {
		t.Helper()
		g.frame++
		d := g.farmInputDirection()
		got := g.player.current.action
		if got != want || (d != protocol.DirectionStop) != (want == playerMoving) {
			t.Fatalf("state %v dir %v want %v", got, d, want)
		}
	}
	check(playerLocked)
	g.controls.keys[e.KeyW].held = false
	check(playerLocked)
	check(playerIdle)
	g.controls.keys[e.KeyW].held = true
	check(playerMoving)
	g.cadence.visual = mmoCadenceVisual{id: "test", start: time.Now()}
	check(playerUsingTool)
}

func TestMMOStateLocation(t *testing.T) {
	var g mmoShell
	if g.location() != locationFarm {
		t.Fatal("farm")
	}
	g.town.mode = "joining"
	if g.location() != locationTransition {
		t.Fatal("pending join")
	}
	g.town.mode = "town"
	g.recovery.active = true
	if g.location() != locationTown {
		t.Fatal("lost recovery target")
	}
	g.indoor.mode = "room"
	if g.location() != locationTransition {
		t.Fatal("conflicting modes")
	}
	g.town.mode = ""
	caps := g.farmCapabilities()
	if g.location() != locationIndoor || caps.refresh || !caps.help {
		t.Fatal("indoor capability gates")
	}
}
