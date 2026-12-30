package desktop

import (
	"bytes"
	"encoding/json"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverSystemMenuNeutralAndSelection(t *testing.T) {
	var p riverSystemMenu
	p.begin()
	send := func(in riverSystemInput) bool { in.focused = true; return p.step(in) }
	if !p.blocks() || !p.open || !p.neutral || p.focus != riverSystemStay {
		t.Fatal("not safe default", p)
	}
	if send(riverSystemInput{escape: true, activate: true, down: true}) || !p.open || !p.neutral {
		t.Fatal("opening edge reused", p)
	}
	if send(riverSystemInput{quiet: true, activate: true}) || !p.open || p.neutral {
		t.Fatal("neutral frame reused", p)
	}
	if send(riverSystemInput{choose: true, activate: true}) || p.focus != riverSystemLeave {
		t.Fatal("navigation and activate committed", p)
	}
	if !send(riverSystemInput{activate: true}) || !p.open || !p.neutral || p.focus != riverSystemStay {
		t.Fatal("exit review not requested once", p)
	}
	if send(riverSystemInput{activate: true}) {
		t.Fatal("held activation requested second review")
	}
	send(riverSystemInput{quiet: true})
	// Press+release must be in the same hitbox. In-flight click on loss of
	// focus must not be replayed after focus returns.
	if send(riverSystemInput{press: true, hit: riverSystemLeave, down: true}) || p.pressed != riverSystemLeave {
		t.Fatal("press performed action")
	}
	p.step(riverSystemInput{focused: false})
	if send(riverSystemInput{release: true, hit: riverSystemLeave}) || !p.neutral {
		t.Fatal("focus-loss release reused")
	}
	send(riverSystemInput{quiet: true})
	send(riverSystemInput{press: true, hit: riverSystemStay, down: true})
	if send(riverSystemInput{release: true, hit: riverSystemLeave}) || !p.open {
		t.Fatal("drag changed action")
	}
	if send(riverSystemInput{escape: true, activate: true}) || p.open || !p.neutral || !p.blocks() {
		t.Fatal("Escape didn't resume safely", p)
	}
	if send(riverSystemInput{activate: true, down: true}) || !p.blocks() {
		t.Fatal("closing input leaked")
	}
	if send(riverSystemInput{quiet: true}) || p.blocks() {
		t.Fatal("neutral release failed")
	}
}

func TestRiverSystemEscapeToolThenPause(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s, tool: r.Pour, moving: -1, dir: r.At(1, 0)}
	before, _ := json.Marshal(s)
	if err := g.routeRiverSystemEscape(); err != nil || g.tool != riverBareHand || g.systemMenu.open || !g.systemMenu.neutral {
		t.Fatal("did not deselect selected tool", err)
	}
	g.systemMenu.neutral = false
	if err := g.routeRiverSystemEscape(); err != nil || !g.systemMenu.open || g.saveExit.open || !g.systemMenu.neutral {
		t.Fatal("did not pause", err)
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("tool deselect/pause changed world")
	}
}

func TestRiverSystemEscapeExistingCancellation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*riverGame)
		good    func(*riverGame) bool
	}{
		{"held", func(g *riverGame) { g.held = 12 }, func(g *riverGame) bool { return g.held == 0 && g.tool == r.Pour }},
		{"build", func(g *riverGame) { g.build = true }, func(g *riverGame) bool { return !g.build }},
		{"move", func(g *riverGame) { g.moving = 0 }, func(g *riverGame) bool { return g.moving == -1 }},
		{"clear quote", func(g *riverGame) { g.plantClear.active = true }, func(g *riverGame) bool { return !g.plantClear.active }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &riverGame{s: r.New(), tool: r.Pour, moving: -1, dir: r.At(1, 0)}
			tc.prepare(g)
			if err := g.routeRiverSystemEscape(); err != nil || g.systemMenu.open || !g.systemMenu.neutral || !tc.good(g) {
				t.Fatal("old cancellation skipped", err)
			}
		})
	}
	// Right click takes the legacy riverInput.cancel path, never the new
	// opt-in Esc/B route, even with an unequipped hand.
	g := &riverGame{s: r.New(), tool: riverBareHand, moving: -1, dir: r.At(1, 0)}
	if err := g.stepRiver(riverInput{cancel: true}, 0, 0, false); err != nil || g.systemMenu.blocks() {
		t.Fatal("legacy cancel opened Pause", err)
	}
}

func TestRiverSystemEscapeSceneAndModalPrecedence(t *testing.T) {
	for _, scene := range []string{"farm", "town", "interior"} {
		t.Run(scene, func(t *testing.T) {
			g := &riverGame{s: r.New(), tool: riverBareHand, moving: -1, dir: r.At(1, 0)}
			switch scene {
			case "town":
				if err := g.collectionQAEnterTown(r.At(19, 28)); err != nil {
					t.Fatal(err)
				}
				g.townUI.bag = true
				if !g.riverEscapeExistingModal() {
					t.Fatal("town bag lost precedence")
				}
				g.townUI.bag = false
			case "interior":
				g.s.Player = g.s.Objects[0].Door().Center()
				if !g.s.EnterInterior() {
					t.Fatal("enter")
				}
				g.interiorUI.build = true
				if !g.riverEscapeExistingModal() {
					t.Fatal("interior build lost precedence")
				}
				g.interiorUI.build = false
			default:
				g.inv.open = true
				if !g.riverEscapeExistingModal() {
					t.Fatal("bag lost precedence")
				}
				g.inv.open = false
			}
			g.help = true
			if !g.riverEscapeExistingModal() {
				t.Fatal("help lost precedence")
			}
			g.help = false
			if g.riverEscapeExistingModal() {
				t.Fatal("plain scene blocked")
			}
			before, _ := json.Marshal(g.s)
			if err := g.routeRiverSystemEscape(); err != nil || !g.systemMenu.open {
				t.Fatal("menu unavailable", scene, err)
			}
			after, _ := json.Marshal(g.s)
			if !bytes.Equal(before, after) {
				t.Fatal("plain escape mutated state", scene)
			}
		})
	}
}

func TestRiverSystemMenuMissedReleaseAndWindowX(t *testing.T) {
	var p riverSystemMenu
	p.begin()
	send := func(in riverSystemInput) bool { in.focused = true; return p.step(in) }
	send(riverSystemInput{quiet: true})
	if send(riverSystemInput{release: true, hit: riverSystemLeave}) {
		t.Fatal("stale release committed")
	}
	send(riverSystemInput{press: true, down: true, hit: riverSystemLeave})
	if send(riverSystemInput{hit: 0}) || p.pressed != 0 {
		t.Fatal("dragged-out physical release committed")
	}
	send(riverSystemInput{press: true, down: true, hit: riverSystemLeave})
	if !send(riverSystemInput{hit: riverSystemLeave}) || !p.neutral {
		t.Fatal("missed release with exact press/hit was not recovered")
	}
	if send(riverSystemInput{release: true, hit: riverSystemLeave}) {
		t.Fatal("duplicate release committed")
	}

	g := &riverGame{s: r.New(), tool: riverBareHand, moving: -1}
	g.systemMenu.begin()
	before, _ := json.Marshal(g.s)
	g.requestRiverSystemExit()
	if !g.saveExit.open || !g.saveExit.saveBeforeExit || g.saveExit.discard || !g.systemMenu.open || !g.systemMenu.neutral {
		t.Fatal("window X did not request guarded exit")
	}
	g.saveExit = riverSaveExit{open: true, failure: riverSaveExitConflict, discard: true}
	g.systemMenu.neutral = false
	g.requestRiverSystemExit()
	if !g.saveExit.open || g.saveExit.saveBeforeExit || g.saveExit.failure != riverSaveExitConflict || g.saveExit.discard || !g.systemMenu.neutral {
		t.Fatal("X replaced or confirmed failed save")
	}
	after, _ := json.Marshal(g.s)
	if !bytes.Equal(before, after) {
		t.Fatal("window X changed world")
	}
}
