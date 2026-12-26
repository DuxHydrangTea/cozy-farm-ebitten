package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func invCenter(id int) (int, int) { b := invBox(id); return b.x + b.w/2, b.y + b.h/2 }
func (g *riverGame) testInvDrag(a, b int) {
	x, y := invCenter(a)
	g.invPointer(x, y, true, true, false)
	if b > 0 {
		x, y = invCenter(b)
	} else {
		x, y = 1100, 360
	}
	g.invPointer(x, y, false, true, false)
	g.invPointer(x, y, false, false, true)
}

func TestRiverGridDragInventoryAndHotbar(t *testing.T) {
	s := r.New()
	g := riverGame{s: s, moving: -1, dir: r.At(1, 0)}
	g.openRiverBag()
	t.Cleanup(func() { g.closeRiverInventory("") })
	wantFence := r.QuickConstruction(r.Fence)
	wantBloom := r.QuickConstruction(r.Bloom)
	items := g.invItems()
	if items[0] != r.QuickMaterials || items[1] != wantFence || items[2] != wantBloom || items[3] != r.QuickEmpty {
		t.Fatalf("initial grid: %v", items)
	}
	beforeStock, beforeWood := s.Stock, s.Wood
	g.testInvDrag(invGrid+1, invQuick)
	g.testInvDrag(invGrid+2, invQuick+1)
	if (*g.quickLinks()) != (r.QuickSlots{wantFence, wantBloom, r.QuickEmpty}) {
		t.Fatal((*g.quickLinks()))
	}
	g.testInvDrag(invQuick, invQuick+1)
	if (*g.quickLinks()) != (r.QuickSlots{wantBloom, wantFence, r.QuickEmpty}) {
		t.Fatal("quick swap", (*g.quickLinks()))
	}
	g.testInvDrag(invQuick+1, 0)
	if (*g.quickLinks())[1] != wantFence {
		t.Fatal("invalid release must cancel")
	}
	g.testInvDrag(invQuick+1, invGrid+15)
	if (*g.quickLinks())[1] != r.QuickEmpty || g.inv.selected != wantFence {
		t.Fatal("return to grid", (*g.quickLinks()))
	}
	g.invPointer(1100, 360, false, false, true)
	if s.Stock != beforeStock || s.Wood != beforeWood || g.held != 0 || g.mouseWorld {
		t.Fatal("drag changed stock / leaked into world")
	}
	g.testInvDrag(invGrid+15, invQuick+2)
	if (*g.quickLinks())[2] != r.QuickEmpty {
		t.Fatal("empty cell bound")
	}
	g.inv.selected = wantFence
	g.inv.focus = invQuick + 2
	g.invAction(g.inv.focus) // Arrow-focused pad A/Enter is equivalent to drag-to-bind.
	if (*g.quickLinks())[2] != wantFence {
		t.Fatal("accessible bind")
	}
	g.inventoryUnbind()
	if (*g.quickLinks())[2] != r.QuickEmpty {
		t.Fatal("accessible unbind")
	}
}
func TestRiverGridWarehouseBlocksHotbarAndTransfersOnlyOnConfirm(t *testing.T) {
	s := r.New()
	idx := -1
	for i, o := range s.Objects {
		if o.Kind == r.Shed {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("shed")
	}
	s.Player = s.Objects[idx].Door().Center()
	s.Objects[idx].Stored = 7
	ref, ok := s.InventoryShedRef(idx)
	if !ok {
		t.Fatal("shed ref")
	}
	g := riverGame{s: s, moving: -1}
	g.openRiverShed(ref)
	t.Cleanup(func() { g.closeRiverInventory("") })
	g.invAction(invShedTab)
	if g.invItems()[0] != r.QuickMaterials || g.invItems()[1] != r.QuickEmpty || g.invQuantity(r.QuickMaterials) != 7 {
		t.Fatal("shed grid")
	}
	g.testInvDrag(invGrid, invQuick)
	g.invAction(invQuick)
	if (*g.quickLinks())[0] != r.QuickEmpty {
		t.Fatal("warehouse item bound")
	}
	wood := s.Wood
	g.invAction(invFive)
	g.invAction(invConfirm)
	if !g.inv.review || s.Objects[idx].Stored != 7 {
		t.Fatal("review mutated")
	}
	g.invAction(invConfirm)
	if g.inv.review || s.Objects[idx].Stored != 2 || s.Wood != wood+5 {
		t.Fatal("withdraw")
	}
	g.invAction(invBagTab)
	g.testInvDrag(invGrid, invQuick)
	if (*g.quickLinks())[0] != r.QuickMaterials || (*g.quickLinks())[0].Quantity(s) != wood+5 {
		t.Fatal("withdrawn materials can bind")
	}
}
func TestRiverHotbarActivateExactItemAndNeverUsesWorldClick(t *testing.T) {
	s := r.New()
	g := riverGame{s: s, moving: -1, kind: r.Fence, dir: r.At(1, 0)}
	g.quickLinks().Assign(s, 0, r.QuickConstruction(r.Bloom))
	g.quickLinks().Assign(s, 1, r.QuickMaterials)
	before := s.Stock
	var in riverInput
	for _, c := range g.controlsHUD() {
		if c.id != 6 {
			continue
		}
		x, y := c.b.x+10, c.b.y+10
		g.routeMouse(&in, x, y, true, true, false)
		g.routeMouse(&in, x, y, false, false, true)
	}
	if in.number != 6 || in.use || in.down {
		t.Fatalf("HUD did not own click: %+v", in)
	}
	if err := g.stepRiver(in, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.kind != r.Bloom || g.preview.Kind != r.Bloom || !g.build || s.Stock != before {
		t.Fatal("quick click should preview exact type, not place")
	}
	if err := g.stepRiver(riverInput{number: 7}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	defer g.closeRiverInventory("")
	if !g.inv.open || g.inv.selected != r.QuickMaterials || s.Wood != 12 {
		t.Fatal("materials must inspect without consumption")
	}
	g.closeRiverInventory("")
	if err := g.stepRiver(riverInput{number: 4}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.build || g.tool != r.Reap {
		t.Fatal("keys 1–5 still select tools")
	}
	s.Stock[r.Bloom] = 0
	if g.selectRiverHotbar(6) || g.build {
		t.Fatal("depleted link should not equip")
	}
	g.s = r.New()
	if g.quickLinks()[0] != r.QuickEmpty {
		t.Fatal("links leaked to a different farm")
	}
	g.s = s
	g.quickActive = 8
	if g.quickLinks()[0] != r.QuickConstruction(r.Bloom) || g.quickLinks()[0].Quantity(s) != 0 || g.quickActive != 0 {
		t.Fatal("returning to original farm should restore depleted link but not active preview")
	}
}

func TestRiverInventoryPadDirectionAndReviewFocusTrapped(t *testing.T) {
	s := r.New()
	g := riverGame{s: s, moving: -1}
	g.openRiverBag()
	t.Cleanup(func() { g.closeRiverInventory("") })
	g.invNavigate(1, 0)
	if g.inv.focus != invGrid+1 || g.inv.selected != r.QuickConstruction(r.Fence) {
		t.Fatal("D-pad right should select next grid cell", g.inv.focus, g.inv.selected)
	}
	g.inv.focus = invQuick
	g.invNavigate(1, 0)
	if g.inv.focus != invQuick+1 {
		t.Fatal("D-pad right next quick slot", g.inv.focus)
	}
	g.invAction(g.inv.focus)
	if (*g.quickLinks())[1] != r.QuickConstruction(r.Fence) {
		t.Fatal("A button should assign focused slot")
	}
}
