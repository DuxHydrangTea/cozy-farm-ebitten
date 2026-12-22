package desktop

import (
	"slices"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverInputHintsUseActivityNotConnectionOrNoise(t *testing.T) {
	var h riverInputHints
	h.observe(17, 650, false, false, false)
	if h.pad {
		t.Fatal("initial idle input must retain keyboard labels")
	}
	h.observe(17, 650, false, true, true)
	h.observe(18, 649, false, false, true)
	if !h.pad {
		t.Fatal("parked mouse jitter displaced actual controller use")
	}
	h.observe(18, 651, true, false, true)
	h.observe(18, 651, false, false, true)
	if h.pad {
		t.Fatal("held stick displaced fresh keyboard/mouse button input")
	}
	h.observe(18, 651, false, false, false)
	h.observe(18, 651, false, false, true)
	if !h.pad {
		t.Fatal("moving a stick from neutral did not enable controller hints")
	}
	h.observe(200, 420, false, false, true)
	if h.pad {
		t.Fatal("moving the mouse back did not restore keyboard/mouse hints")
	}
	h.observe(200, 420, false, true, false)
	h.observe(-1, -1, false, false, false)
	h.observe(5, 5, false, false, false)
	if !h.pad {
		t.Fatal("crossing the window boundary changed input without using it")
	}
}

func TestRiverHUDHintsMatchBindingsInEachMode(t *testing.T) {
	g := farmCheckGame()
	g.tool = r.Pour
	byID := func(id int) riverControl {
		for _, c := range g.controlsHUD() {
			if c.id == id {
				return g.riverPresentControl(c)
			}
		}
		t.Fatalf("control %d unavailable", id)
		return riverControl{}
	}
	assert := func(want map[int]string) {
		for id, key := range want {
			if c := byID(id); c.key != key {
				t.Errorf("%s (%d) hint %q, want %q", c.label, id, c.key, key)
			}
		}
	}
	assert(map[int]string{rhMap: "F4", rhFarm: "F2", rhAct: "E", rhInventory: "I", rhCrop: "G", rhHelp: "F1", 3: "3", 6: "6"})
	g.inputHints.pad = true
	assert(map[int]string{rhMap: "LT", rhFarm: "L3", rhAct: "X", rhInventory: "Menu", rhCrop: "R3", rhHelp: "Túi > R3", 2: "", 3: "A", 6: "←", 7: "↑", 8: "→"})
	g.msg = riverSleepHint
	if !strings.Contains(g.riverDisplayedNotice(), "bấm X") || !strings.HasPrefix(g.riverPlacementPrompt(), "A đặt") {
		t.Fatal("status prompts failed to follow controller bindings")
	}
	g.build = true
	assert(map[int]string{rhBuild: "Y", rhBuy: "→", rhCraft: "←", rhMove: "↑", rhRemove: "↓", rhCancel: "B", 6: ""})
	g.inputHints.pad = false
	assert(map[int]string{rhBuild: "B", rhBuy: "P", rhCraft: "C", rhMove: "M", rhRemove: "R", rhCancel: "Esc", 6: "6"})
	if g.riverDisplayedNotice() != riverSleepHint || !strings.Contains(g.riverPlacementPrompt(), "Space") || !strings.Contains(g.riverPlacementPrompt(), "nhấp") {
		t.Fatal("restored keyboard and mouse labels do not match actual placement actions")
	}
}

func TestRiverInventoryHelpKeepsBagAndBlocksUnderlyingSeedPicker(t *testing.T) {
	g := farmCheckGame()
	g.frame, g.held = 3599, 17
	before := g.s.Minutes
	g.inv = riverInventory{open: true, amount: 1, focus: invGrid, source: g.s, selected: r.QuickMaterials, dragged: r.QuickMaterials, dragging: true, pressed: invGrid}
	if !slices.Contains(g.invActions(), invHelp) || g.invHit(invBox(invHelp).x+1, invBox(invHelp).y+1) != invHelp {
		t.Fatal("Help is not in the same clickable and keyboard/D-pad focus set as the bag")
	}
	g.inv.review = true
	if g.openRiverInventoryHelp() || slices.Contains(g.invActions(), invHelp) {
		t.Fatal("Help interrupted a pending transfer review")
	}
	g.inv.review = false
	if !g.openRiverInventoryHelp() || !g.help || !g.inv.open || g.inv.focus != invGrid || g.inv.selected != r.QuickMaterials ||
		g.inv.pressed != 0 || g.inv.dragging || g.inv.dragged != r.QuickEmpty || g.held != 0 || g.riverHelpBack().label != "Về túi" {
		t.Fatal("opening Help changed the logical bag state or retained an unsafe pointer drag")
	}
	if g.tryOpenCropPicker(true) || g.cropPicker {
		t.Fatal("Help R3 leaked into the underlying seed picker")
	}
	if !g.riverHelpFrame(false, true) || g.help || !g.inv.open || g.inv.focus != invGrid || g.inv.selected != r.QuickMaterials {
		t.Fatal("Back left the bag instead of restoring it")
	}
	if g.s.Minutes != before || g.frame != 3599 || g.cropPicker {
		t.Fatal("opening or closing Help advanced world time or opened a second modal")
	}

	b := invBox(invHelp)
	g.invPointer(b.x+1, b.y+1, true, true, false)
	g.invPointer(b.x+1, b.y+1, false, false, true)
	if !g.help || g.inv.focus != invHelp {
		t.Fatal("clicking the visible Help control did not open it")
	}
	g.riverHelpFrame(false, true)
	g.invNavigate(1, 0)
	if g.inv.focus == invHelp || !g.inv.open {
		t.Fatal("focus could not move safely from Help back through the bag")
	}
}
