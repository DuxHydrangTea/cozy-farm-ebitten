package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func riverGestureBag(t *testing.T) *riverGame {
	t.Helper()
	g := farmCheckGame()
	g.openRiverBag()
	t.Cleanup(func() { g.closeRiverInventory("") })
	return g
}

func TestRiverInventoryGestureUnbindCannotFollowNewSelection(t *testing.T) {
	for _, roundTrip := range []bool{false, true} {
		name := "change selection"
		if roundTrip {
			name = "change and return"
		}
		t.Run(name, func(t *testing.T) {
			g := riverGestureBag(t)
			fence, bloom := r.QuickConstruction(r.Fence), r.QuickConstruction(r.Bloom)
			if !g.quickAssign(0, fence) || !g.quickAssign(1, bloom) {
				t.Fatal("failed to bind two live shortcuts")
			}
			g.invNavigate(1, 0)
			if g.inv.selected != fence {
				t.Fatal("expected Fence", g.inv.selected)
			}
			x, y := invCenter(invUnbind)
			g.invPointer(x, y, true, true, false)
			if g.inv.pressed != invUnbind {
				t.Fatal("mouse did not press Unbind")
			}
			g.invNavigate(1, 0)
			if g.inv.selected != bloom {
				t.Fatal("D-pad must select Flowers", g.inv.selected)
			}
			if roundTrip {
				g.invNavigate(-1, 0)
				if g.inv.selected != fence {
					t.Fatal("D-pad must return to Fence")
				}
			}
			g.invPointer(x, y, false, false, true)
			if got := *g.quickLinks(); got != (r.QuickSlots{fence, bloom}) {
				t.Fatalf("stale Unbind changed live shortcuts: %v", got)
			}
		})
	}
}

func TestRiverInventoryGestureQuickDragCannotMoveReplacement(t *testing.T) {
	for _, drop := range []int{invGrid + 4, invQuick + 2} {
		for _, raw := range []bool{false, true} {
			name := "rebind by another control"
			if raw {
				name = "replace actual binding directly"
			}
			if drop < invQuick {
				name += " then drop to grid"
			} else {
				name += " then swap"
			}
			t.Run(name, func(t *testing.T) {
				g := riverGestureBag(t)
				fence, bloom := r.QuickConstruction(r.Fence), r.QuickConstruction(r.Bloom)
				if !g.quickAssign(0, fence) || !g.quickAssign(1, bloom) {
					t.Fatal("bind fixture")
				}
				x, y := invCenter(invQuick)
				g.invPointer(x, y, true, true, false)
				dx, dy := invCenter(drop)
				g.invPointer(dx, dy, false, true, false)
				if !g.inv.dragging || g.inv.dragged != fence {
					t.Fatal("mouse did not start dragging Fence")
				}
				if raw {
					if !g.quickLinks().Assign(g.s, 0, bloom) {
						t.Fatal("direct rebind failed")
					}
				} else {
					g.inv.selected, g.inv.focus = bloom, invQuick
					g.invAction(invQuick) // A/Enter/quick number.
				}
				before := *g.quickLinks()
				if before != (r.QuickSlots{bloom}) {
					t.Fatalf("different control must rebind: %v", before)
				}
				g.invPointer(dx, dy, false, false, true)
				if got := *g.quickLinks(); got != before || g.inv.dragging || g.inv.pressed != 0 || g.inv.dragged != r.QuickEmpty {
					t.Fatalf("old drag moved replacement %v (want %v)", got, before)
				}
			})
		}
	}
}

func TestRiverInventoryGestureMouseDoesNotConfirmNewWarehouseQuote(t *testing.T) {
	g := farmCheckGame()
	const idx = 1
	if g.s.Objects[idx].Kind != r.Shed {
		t.Fatal("starter shed missing")
	}
	g.s.Player = g.s.Objects[idx].Door().Center()
	ref, ok := g.s.InventoryShedRef(idx)
	if !ok {
		t.Fatal("shed ref")
	}
	g.openRiverShed(ref)
	t.Cleanup(func() { g.closeRiverInventory("") })
	g.invAction(invFive)
	g.inv.focus = invConfirm
	x, y := invCenter(invConfirm)
	g.invPointer(x, y, true, true, false)
	if g.inv.pressed != invConfirm || g.inv.review {
		t.Fatal("pointer must hold only the preview button")
	}
	g.invAction(invConfirm) // A opens the review while the mouse is still down.
	before := g.s.Wood
	if !g.inv.review || g.inv.quote.Amount != 5 {
		t.Fatal("expected valid five-wood review")
	}
	g.invPointer(x, y, false, false, true)
	if !g.inv.review || g.s.Wood != before || g.s.Objects[idx].Stored != 0 || g.inv.quote.Amount != 5 {
		t.Fatal("release entered a review it did not press, or discarded the valid quote")
	}
	g.invPointer(x, y, true, true, false)
	g.invPointer(x, y, false, false, true)
	if g.inv.review || g.s.Wood != before-5 || g.s.Objects[idx].Stored != 5 {
		t.Fatal("fresh press/confirm did not commit exactly one valid transfer")
	}
	g.invPointer(x, y, false, false, true)
	if g.inv.review || g.s.Wood != before-5 || g.s.Objects[idx].Stored != 5 {
		t.Fatal("an unpaired release must not reopen or commit anything")
	}
}

func TestRiverInventoryGestureIgnoresHoverAndAllowsFreshActions(t *testing.T) {
	g := riverGestureBag(t)
	fence, bloom := r.QuickConstruction(r.Fence), r.QuickConstruction(r.Bloom)
	if !g.quickAssign(0, fence) || !g.quickAssign(1, bloom) {
		t.Fatal("bind fixture")
	}
	g.invNavigate(1, 0)
	x, y := invCenter(invUnbind)
	g.invPointer(x, y, true, true, false)
	hx, hy := invCenter(invGrid + 2)
	g.invPointer(hx, hy, false, true, false) // Harmless hover while the button is held.
	g.invAction(invGrid + 1)                 // No-op selection; already focused and selected.
	g.invPointer(x, y, false, false, true)
	if got := *g.quickLinks(); got != (r.QuickSlots{r.QuickEmpty, bloom}) || !strings.Contains(g.inv.message, "Đã gỡ") {
		t.Fatalf("same logical button lost its gesture: %v %q", got, g.inv.message)
	}
	g.testInvDrag(invGrid+1, invQuick)
	g.testInvDrag(invQuick, invQuick+1)
	g.testInvDrag(invQuick, invGrid+15)
	if g.inv.selected != bloom || *g.quickLinks() != (r.QuickSlots{r.QuickEmpty, fence}) {
		t.Fatalf("ordinary bind, swap and return did not keep identity: %v", *g.quickLinks())
	}
}

func TestRiverInventoryGestureSaveExitModalDisarmsImmediately(t *testing.T) {
	g := riverGestureBag(t)
	fence := r.QuickConstruction(r.Fence)
	if !g.quickAssign(0, fence) {
		t.Fatal("bind fixture")
	}
	g.invNavigate(1, 0)
	x, y := invCenter(invUnbind)
	g.invPointer(x, y, true, true, false)
	if g.inv.pressed != invUnbind {
		t.Fatal("mouse must hold Unbind")
	}
	g.saveExit.open = true
	if err := g.Update(); err != nil {
		t.Fatal(err)
	}
	if g.inv.pressed != 0 || !g.inv.open {
		t.Fatal("the modal must disarm the mouse while leaving the Bag underneath")
	}
	g.saveExit.open = false
	g.invPointer(x, y, false, false, true)
	if g.quickLinks()[0] != fence {
		t.Fatal("release after the modal changed a saved quick slot")
	}
}

func TestRiverInventoryGestureBagExitDisarmsBeforeModalUpdate(t *testing.T) {
	g := riverGestureBag(t)
	fence := r.QuickConstruction(r.Fence)
	if !g.quickAssign(0, fence) {
		t.Fatal("bind fixture")
	}
	old := g.inv.selected
	x, y := invCenter(invQuick)
	g.invPointer(x, y, true, true, false)
	if g.inv.pressed != invQuick || g.inv.dragged != fence || g.inv.dragging {
		t.Fatal("mouse should own the still-held source slot")
	}
	g.invAction(invExit)
	if !g.saveExit.open || !g.saveExit.saveBeforeExit || !g.inv.open ||
		g.inv.pressed != 0 || g.inv.dragged != r.QuickEmpty {
		t.Fatal("accepted guarded Exit must disarm the Bag immediately without closing it")
	}
	g.saveExit = riverSaveExit{} // Cancel the fixture modal; do not use any save.
	g.invPointer(x, y, false, false, true)
	if g.inv.selected != old || g.quickLinks()[0] != fence {
		t.Fatal("stale release still inspected or changed the underlying Bag slot")
	}
}
