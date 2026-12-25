package desktop

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func fishingStateBytes(t *testing.T, s *r.State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestRiverFishingQADispatchAndGameRoute(t *testing.T) {
	for _, scene := range []string{"fishing-intro", "fishing-pond", "fishing-lake-pier", "fishing-river-bridge", "fishing-wait", "fishing-bite", "fishing-reel", "fishing-pending", "fishing-full", "fishing-claimed", "fishing-release", "fishing-assist"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			if err := g.prepareRiverFarmQAScene(scene); err != nil {
				t.Fatal(err)
			}
			if g.path != "" {
				t.Fatal("debug route accessed save")
			}
		})
	}
	if matched, err := farmCheckGame().prepareRiverFishingQA("fishing-invented"); !matched || err == nil {
		t.Fatal("invalid prefix silently fell through")
	}
}
func TestRiverFishingIntroRequiresDurableWriterAndNoSilentFixture(t *testing.T) {
	g := farmCheckGame()
	g.fishingSyncOwner()
	if err := g.fishQAStance(r.FishingTownPond); err != nil {
		t.Fatal(err)
	}
	g.fishingToggle()
	if g.fishing.panel != fishPanelIntro {
		t.Fatal("intro")
	}
	g.fishingPanelAction(fishChoiceClaim, false, false)
	if _, rod := g.fishingStatus(); rod {
		t.Fatal("normal unsaved view activated fishing")
	}
	g.path = filepath.Join(t.TempDir(), "river.json")
	if err := save.SaveRiver(g.path, g.s); err != nil {
		t.Fatal(err)
	}
	s, rev, err := save.OpenRiverObserved(g.path)
	if err != nil {
		t.Fatal(err)
	}
	g.s, g.saveRevision = s, rev
	g.fishingSyncOwner()
	g.fishingToggle()
	g.fishingIntro(func(string, *r.State) error { return errors.New("synthetic denied write") })
	if _, rod := g.fishingStatus(); rod || g.fishing.selected {
		t.Fatal("failed writer unlocked rod")
	}
	if disk, err := save.OpenRiver(g.path); err != nil {
		t.Fatal(err)
	} else if _, rod, err := disk.FishingStatus(); rod || err != nil {
		t.Fatal("failed writer changed disk", rod, err)
	}
	g.fishingToggle()
	g.fishingIntro(g.writeRiverObserved)
	if _, rod := g.fishingStatus(); !rod || !g.fishing.selected {
		t.Fatal("success did not equip rod")
	}
	disk, err := save.OpenRiver(g.path)
	if err != nil {
		t.Fatal(err)
	}
	if _, rod, err := disk.FishingStatus(); !rod || err != nil {
		t.Fatal("successful writer did not unlock disk", rod, err)
	}
}
func TestRiverFishingPendingModalPreemption(t *testing.T) {
	for _, action := range []int{fishChoiceClaim, fishChoiceRelease} {
		for _, reason := range []string{"failed-close", "quit-confirm", "focus"} {
			name := reason
			if action == fishChoiceClaim {
				name += "-claim"
			} else {
				name += "-release"
			}
			t.Run(name, func(t *testing.T) {
				g := farmCheckGame()
				if err := g.prepareRiverFarmQAScene("fishing-pending"); err != nil {
					t.Fatal(err)
				}
				p := g.fishQAView().Pending
				item := fishItem(p)
				before := fishingStateBytes(t, g.s)
				g.fishingPreview(action)
				g.fishingPanelAction(fishChoiceClaim, true, true)
				if reason == "failed-close" {
					g.path = filepath.Join(t.TempDir(), "failure.json")
					_, closing, _ := g.beginRiverSaveFrame(false, true, func(string, *r.State) error { return errors.New("synthetic save failure") })
					if !closing || !g.saveExit.open {
						t.Fatal("failed save modal not open")
					}
					if err := g.Update(); err != nil {
						t.Fatal(err)
					}
					g.saveExit = riverSaveExit{} // explicit fixture chooses Stay; no input activation
				} else if reason == "quit-confirm" {
					g.saveExit = riverSaveExit{open: true, saveBeforeExit: true}
					if err := g.Update(); err != nil {
						t.Fatal(err)
					}
					g.saveExit = riverSaveExit{}
				} else {
					g.fishingInterruptOldModal()
				}
				g.fishingPanelAction(fishChoiceClaim, true, false) // release of old press only
				if string(fishingStateBytes(t, g.s)) != string(before) || g.fishQAView().Pending == nil {
					t.Fatal("stale release mutated pending, bag or sequence")
				}
				g.fishingToggle()
				g.fishingPreview(action)
				g.fishingPanelAction(fishChoiceClaim, true, true)
				g.fishingPanelAction(fishChoiceClaim, true, false)
				eventSeq := uint64(0)
				count := 0
				if action == fishChoiceClaim {
					eventSeq = 1
					count = 1
				}
				if g.fishQAView().Pending != nil || g.s.Economy.TransactionSeq != eventSeq || g.s.BagQty(item) != count {
					t.Fatal("fresh action did not resolve exactly once")
				}
				g.fishingPanelAction(fishChoiceClaim, true, false)
				if g.s.Economy.TransactionSeq != eventSeq || g.s.BagQty(item) != count {
					t.Fatal("repeat release granted extra item")
				}
			})
		}
	}
}
func TestRiverFishingToolPriorityAndHeldSample(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("fishing-pond"); err != nil {
		t.Fatal(err)
	}
	before, _ := g.s.FishingSnapshot()
	// Existing hotbar selection must stow, not spend a second attempt or
	// convert the held A into a regular tool charge.
	in := riverInput{number: 2, use: true, down: true, fishRaw: riverFishingRawInput{Pad: true}}
	g.fishingToolSwitch(&in, false)
	if g.fishing.selected || in.use || in.down || in.number != 2 {
		t.Fatal("tool selection not preserved")
	}
	after, _ := g.s.FishingSnapshot()
	if before.Progress.CastSerial != after.Progress.CastSerial || g.fishQAView().Phase != r.FishingIdle {
		t.Fatal("stow changed serial")
	}
	g.fishingToggle()
	if !g.fishing.selected {
		t.Fatal("re-equip")
	}
	g.frame++
	if !g.fishingStep(riverInput{fishRaw: riverFishingRawInput{Pad: true}}, int64(g.frame)) {
		t.Fatal("rod lost held action ownership")
	}
	after, _ = g.s.FishingSnapshot()
	if before.Progress.CastSerial != after.Progress.CastSerial {
		t.Fatal("held input cast immediately")
	}
	// E/X still belongs to the underlying interaction route.
	g.pointer = true
	if g.fishingStep(riverInput{act: true}, int64(g.frame+1)) || !g.pointer {
		t.Fatal("rod captured interaction or changed aim")
	}
}
