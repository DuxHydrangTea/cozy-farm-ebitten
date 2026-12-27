package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	"slices"
	"testing"
)

func TestRiverInventoryUIActions(t *testing.T) {
	s := r.New()
	idx := -1
	for i, o := range s.Objects {
		if o.Kind == r.Shed {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("no shed")
	}
	s.Player = s.Objects[idx].Door().Center()
	s.Wood = 12
	s.Objects[idx].Stored = 8
	ref, ok := s.InventoryShedRef(idx)
	if !ok {
		t.Fatal("no ref")
	}
	g := riverGame{s: s, moving: -1}
	t.Cleanup(func() { g.closeRiverInventory("") })
	g.openRiverShed(ref)
	g.invAction(invFive)
	if s.Wood != 12 || s.Objects[idx].Stored != 8 || g.inv.review {
		t.Fatal("selection mutated")
	}
	g.invAction(invConfirm)
	if !g.inv.review || s.Wood != 12 || s.Objects[idx].Stored != 8 {
		t.Fatal("preview mutated")
	}
	g.invAction(invConfirm)
	if g.inv.review || s.Wood != 7 || s.Objects[idx].Stored != 13 {
		t.Fatal("deposit")
	}
	g.invAction(invWithdraw)
	g.invAction(invOne)
	g.invAction(invConfirm)
	g.invAction(invConfirm)
	if s.Wood != 8 || s.Objects[idx].Stored != 12 {
		t.Fatal("withdraw")
	}
	g.invAction(invDeposit)
	g.invAction(invFive)
	g.invAction(invConfirm)
	s.Wood--
	g.invAction(invConfirm)
	if g.inv.review || s.Wood != 7 || s.Objects[idx].Stored != 12 {
		t.Fatal("stale must not transfer")
	}
	g.invAction(invConfirm)
	g.invAction(invClose)
	if g.inv.review || !g.inv.open {
		t.Fatal("cancel review")
	}
	g.invAction(invClose)
	if g.inv.open {
		t.Fatal("close")
	}
}
func TestRiverInventoryOnShedAndBag(t *testing.T) {
	s := r.New()
	g := riverGame{s: s, dir: r.At(-1, 0), moving: -1}
	t.Cleanup(func() { g.closeRiverInventory("") })
	idx := -1
	for i, o := range s.Objects {
		if o.Kind == r.Shed {
			idx = i
			break
		}
	}
	s.Player = s.Objects[idx].Door().Center()
	g.aim = s.Objects[idx].Foot
	old := s.Wood
	if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if !g.warehousePanel.open || g.inv.open || s.Wood != old || s.Warehouse != nil {
		t.Fatal("E must open shared warehouse without transfer or migration")
	}
	g.activateWarehouse(whWood)
	if g.warehousePanel.open || !g.inv.open || !g.inv.warehouse || s.Wood != old {
		t.Fatal("Gỗ must open original local ledger without transfer")
	}
	g.invAction(invClose)
	g.openRiverBag()
	if !g.inv.open || g.inv.warehouse {
		t.Fatal("bag")
	}
}

// Confirm must not reuse a reviewed transfer after leaving the shed vicinity.
func TestRiverInventoryClosesWhenOutOfRange(t *testing.T) {
	s := r.New()
	g := riverGame{s: s, moving: -1}
	t.Cleanup(func() { g.closeRiverInventory("") })
	idx := -1
	for i, obj := range s.Objects {
		if obj.Kind == r.Shed {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("no shed")
	}
	s.Player = s.Objects[idx].Door().Center()
	s.Objects[idx].Stored = 8
	ref, ok := s.InventoryShedRef(idx)
	if !ok {
		t.Fatal("no ref")
	}
	g.openRiverShed(ref)
	g.invAction(invConfirm)
	if !g.inv.review {
		t.Fatal("preview did not open")
	}
	s.Player = r.At(0, 0).Center()
	g.invAction(invConfirm)
	if g.inv.open || s.Wood != 12 || s.Objects[idx].Stored != 8 || g.msg != "Bạn đã rời xa cửa kho • Đã đóng kho" {
		t.Fatal("leaving the shed did not cancel the reviewed transfer")
	}
}

func TestRiverInventoryAmbiguousShedDoesNotAutoTransfer(t *testing.T) {
	s := r.New()
	g := riverGame{s: s, dir: r.At(-1, 0), moving: -1}
	idx := -1
	for i, obj := range s.Objects {
		if obj.Kind == r.Shed {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("no shed")
	}
	s.Player = s.Objects[idx].Door().Center()
	g.aim = s.Objects[idx].Foot
	s.Objects = append(s.Objects, s.Objects[idx])
	if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.inv.open || g.warehousePanel.open || s.Warehouse != nil || s.Wood != 12 || s.Objects[idx].Stored != 0 || g.msg != "Không thể mở kho • Không xác định được kho này" {
		t.Fatal("ambiguous shed fell through to legacy auto-transfer")
	}
}

// Arrows and the D-pad both use invNavigate; cursor press/release uses invHit.
func TestRiverWarehouseAvailabilityMatchesInput(t *testing.T) {
	for _, withdrawing := range []bool{false, true} {
		for _, tc := range []struct {
			source, amount int
			extra          []int
		}{
			{0, 1, nil},
			{1, 1, []int{invOne, invMax, invConfirm}},
			{4, 1, []int{invOne, invMax, invPlus, invConfirm}},
			{4, 4, []int{invOne, invMax, invMinus, invConfirm}},
			{5, 1, []int{invOne, invFive, invMax, invPlus, invConfirm}},
			{5, 5, []int{invOne, invFive, invMax, invMinus, invConfirm}},
		} {
			t.Run(fmt.Sprintf("withdraw=%v/source=%d/amount=%d", withdrawing, tc.source, tc.amount), func(t *testing.T) {
				g, index := testRiverWarehouse(t)
				s := g.s
				s.Wood, s.Objects[index].Stored = tc.source, 3
				if withdrawing {
					s.Wood, s.Objects[index].Stored = 3, tc.source
					g.invAction(invWithdraw)
				}
				g.inv.amount = tc.amount
				want := append([]int{invDeposit, invWithdraw}, tc.extra...)
				controls := [...]int{invDeposit, invWithdraw, invOne, invFive, invMax, invMinus, invPlus, invConfirm}
				for _, id := range controls {
					b := invBox(id)
					x, y := b.x+b.w/2, b.y+b.h/2
					enabled := slices.Contains(want, id)
					if (g.invHit(x, y) == id) != enabled || slices.Contains(g.invActions(), id) != enabled {
						t.Fatalf("transfer action %d: want available=%v; menu %v, hit=%d", id, enabled, g.invActions(), g.invHit(x, y))
					}
					if enabled {
						continue
					}
					g.inv.focus, g.inv.message = invGrid, "giữ thông báo"
					g.invPointer(x, y, true, true, false)
					g.invPointer(x, y, false, false, true)
					g.invAction(id)
					if g.inv.amount != tc.amount || g.inv.review || g.inv.focus != invGrid || g.inv.message != "giữ thông báo" {
						t.Fatalf("disabled action %d received focus or activated", id)
					}
				}
				for _, start := range append([]int{invGrid, invClose}, want...) {
					for _, dir := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
						g.inv.focus, g.inv.selected = start, r.QuickMaterials
						g.invNavigate(dir[0], dir[1])
						if id := g.inv.focus; slices.Contains(controls[:], id) && !slices.Contains(want, id) {
							t.Fatalf("direction %v moved from %d to disabled action %d", dir, start, id)
						}
					}
				}
				if tc.source == 0 && withdrawing {
					if g.invItems()[0] != r.QuickEmpty || !slices.Contains(g.invActions(), invGrid) || g.inv.selected != r.QuickMaterials {
						t.Fatal("empty shed should retain its visible materials detail and keyboard-selectable first cell")
					}
				}
			})
		}
	}
}

func TestRiverWarehouseLastMaterialFocus(t *testing.T) {
	for _, direction := range []int{invDeposit, invWithdraw} {
		t.Run(fmt.Sprint(direction), func(t *testing.T) {
			g, index := testRiverWarehouse(t)
			s := g.s
			s.Wood, s.Objects[index].Stored = 1, 1
			g.invAction(direction)
			g.inv.focus = invConfirm
			g.invAction(g.inv.focus)
			if !g.inv.review || s.Wood != 1 || s.Objects[index].Stored != 1 {
				t.Fatal("preview must not move materials")
			}
			g.invAction(g.inv.focus)
			notice := g.inv.message
			if g.inv.review || g.inv.focus != direction || g.invSource() != 0 || notice == "" {
				t.Fatal("last transfer left focus on a disabled confirmation")
			}
			wantWood := 0
			if direction == invWithdraw {
				wantWood = 2
			}
			for i := 0; i < 3; i++ {
				g.invAction(g.inv.focus)
			}
			if s.Wood != wantWood || s.Objects[index].Stored != 2-wantWood || g.inv.message != notice || g.inv.review {
				t.Fatal("repeated confirmation should preserve quantities and success notice")
			}
			// The opposite direction still works via the same Arrow/D-pad route.
			dx := 1
			if direction == invWithdraw {
				dx = -1
			}
			g.invNavigate(dx, 0)
			if g.inv.focus == direction || g.inv.focus != invDeposit && g.inv.focus != invWithdraw {
				t.Fatalf("didn't navigate to opposite direction: %d", g.inv.focus)
			}
			g.invAction(g.inv.focus)
			if g.invSource() != 2 || g.inv.review || s.Wood != wantWood {
				t.Fatal("opposite direction did not become available without moving goods")
			}
		})
	}
}

func testRiverWarehouse(t *testing.T) (*riverGame, int) {
	t.Helper()
	s := r.New()
	for i, obj := range s.Objects {
		if obj.Kind != r.Shed {
			continue
		}
		ref, ok := s.InventoryShedRef(i)
		if !ok {
			t.Fatal("no shed reference")
		}
		s.Player = obj.Door().Center()
		g := &riverGame{s: s, moving: -1}
		g.openRiverShed(ref)
		t.Cleanup(func() { g.closeRiverInventory("") })
		return g, i
	}
	t.Fatal("no shed")
	return nil, -1
}
