package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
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
	if !g.inv.open || !g.inv.warehouse || s.Wood != old {
		t.Fatal("shed opened without transfer")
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
	if g.inv.open || s.Wood != 12 || s.Objects[idx].Stored != 0 || g.msg != "Không thể mở kho • Không xác định được kho này" {
		t.Fatal("ambiguous shed fell through to legacy auto-transfer")
	}
}
