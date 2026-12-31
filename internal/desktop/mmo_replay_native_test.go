//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Release exactly one worker completion to poll. The timeout only detects
// deadlock, it never determines the simulated tick or the recovery deadline.
func replayWorker(t *testing.T, g *mmoShell) {
	t.Helper()
	p := g.pending
	if p == nil {
		t.Fatal("missing worker")
	}
	select {
	case result := <-p.done:
		p.done <- result
		g.poll()
		if g.pending == p {
			t.Fatal("worker was not consumed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker stuck")
	}
}

func TestMMOReplayHarvestRecovery(t *testing.T) {
	g, api, _ := makeMMOCommandQA(t)
	clock := realtime.NewFakeClock(api.farm.ServerTime)
	target := r.At(59, 94)
	before := g.preview.s
	before.Player = target.Add(1, 0).Center()
	before.Fields[target.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: 1}
	encode := func(s *r.State) []byte {
		t.Helper()
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	original := encode(before)
	api.farm.Snapshot = original
	server, err := decodeMMOFarm(api.farm)
	if err != nil {
		t.Fatal(err)
	}
	if server.Use(r.Reap, target, r.At(-1, 0), 0) != 1 {
		t.Fatal("fixture crop is not ready")
	}
	api.farm.Snapshot = encode(server)
	api.failFirst = true

	g.controls.focused = true
	g.frame++
	g.controls.keys[e.KeyD] = mmoButton{held: true, pressed: true}
	g.farmInputDirection()
	g.finishPlayerTick()
	if g.player.output() != protocol.DirectionRight {
		t.Fatal("movement")
	}
	g.frame++
	g.controls.keys[e.KeyD] = mmoButton{released: true}
	g.controls.mouse[e.MouseButtonLeft] = mmoButton{held: true, pressed: true}
	g.farmInputDirection()
	if g.controls.primary().pressed {
		g.newFarmCommand(target)
	}
	g.finishPlayerTick()
	if g.player.current.action != playerLocked || !g.commands.busy {
		t.Fatal("command did not lock movement")
	}
	g.newFarmCommand(target)
	replayWorker(t, g)
	if len(api.requests) != 1 || g.commands.retry == nil || !bytes.Equal(encode(g.preview.s), original) || g.lastRevision != 1 {
		t.Fatal("optimistic mutation or lost intent")
	}

	if !g.tickMMORecovery(clock.Now()) || g.preview != nil || g.recovery.kind != "command-receipt" {
		t.Fatal("missing quarantine")
	}
	clock.Set(g.recovery.next.Add(-time.Nanosecond))
	g.tickMMORecovery(clock.Now())
	if g.pending != nil {
		t.Fatal("early retry")
	}
	clock.Advance(time.Nanosecond)
	g.tickMMORecovery(clock.Now())
	replayWorker(t, g)
	g.poll()
	if len(api.requests) != 2 || !sameMMORequest(api.requests[0], api.requests[1]) || g.commands.retry != nil || g.lastRevision != 2 || g.preview == nil {
		t.Fatal("receipt replay")
	}
	s := g.preview.s
	item := r.ProduceItem(r.CropWheat)
	if s.Player != before.Player || s.Coins != before.Coins || s.Can != before.Can || s.Harvest != before.Harvest+1 || s.Fields[target.ID()].Planted || s.TotalXP <= before.TotalXP || s.BagQty(item) != before.BagQty(item)+before.ItemYield(item) || !bytes.Equal(encode(s), api.farm.Snapshot) {
		t.Fatal("authoritative harvest changed")
	}
	if !g.tickMMORecovery(clock.Now()) || !g.inputFocusBlocked || !g.farmNeutral || g.pending != nil {
		t.Fatal("recovery transition did not require neutral")
	}
}

func TestMMOReplayLocationInput(t *testing.T) {
	g, _, _ := makeMMOCommandQA(t)
	g.controls.focused = true
	for _, step := range []struct {
		town, indoor string
		right        mmoButton
		want         playerState
	}{
		{"", "", mmoButton{pressed: true, held: true}, playerState{locationFarm, playerMoving}},
		{"joining", "", mmoButton{held: true}, playerState{locationTransition, playerLocked}},
		{"town", "", mmoButton{held: true}, playerState{locationTown, playerMoving}},
		{"town", "", mmoButton{released: true}, playerState{locationTown, playerIdle}},
		{"", "entering", mmoButton{}, playerState{locationTransition, playerLocked}},
		{"", "room", mmoButton{pressed: true, held: true}, playerState{locationIndoor, playerMoving}},
		{"", "room", mmoButton{released: true}, playerState{locationIndoor, playerIdle}},
	} {
		g.frame++
		g.town.mode, g.indoor.mode = step.town, step.indoor
		g.controls.keys[e.KeyD] = step.right
		switch g.location() {
		case locationFarm:
			g.farmInputDirection()
		case locationTown:
			g.stepTownPlayer(g.mmoKeyboardDirection(), true, false)
		case locationIndoor:
			g.stepIndoorPlayer(g.indoorDirection(), true, false)
		}
		g.finishPlayerTick()
		if g.player.current != step.want {
			t.Fatalf("tick %d got %+v want %+v", g.frame, g.player.current, step.want)
		}
	}
}
