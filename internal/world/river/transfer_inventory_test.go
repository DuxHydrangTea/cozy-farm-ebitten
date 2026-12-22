package river

import (
	"cozyfarm.local/golang/internal/world"
	"math"
	"reflect"
	"testing"
)

func inventoryFixture(t *testing.T) (*State, InventoryRef) {
	t.Helper()
	s := New()
	for i := range s.Objects {
		if s.Objects[i].Kind == Shed {
			s.Wood = 12
			s.Objects[i].Stored = 8
			s.Player = s.Objects[i].Door().Center()
			ref, ok := s.InventoryShedRef(i)
			if !ok {
				t.Fatal("missing shed")
			}
			return s, ref
		}
	}
	t.Fatal("missing fixture shed")
	return nil, InventoryRef{}
}

func TestInventoryTwoWayAndConservation(t *testing.T) {
	s, ref := inventoryFixture(t)
	before := *s
	q, e := s.PreviewInventoryTransfer(ref, InventoryDeposit, 5)
	if e != nil {
		t.Fatal(e)
	}
	if s.Wood != 12 || s.Objects[1].Stored != 8 {
		t.Fatal("preview mutated")
	}
	if e = s.CommitInventoryTransfer(q); e != nil {
		t.Fatal(e)
	}
	i, _ := s.InventoryShed(ref)
	if s.Wood != 7 || s.Objects[i].Stored != 13 {
		t.Fatal(s.Wood, s.Objects[i].Stored)
	}
	if e = s.CommitInventoryTransfer(q); e == nil {
		t.Fatal("repeat succeeded")
	}
	q, e = s.PreviewInventoryTransfer(ref, InventoryWithdraw, 1)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.CommitInventoryTransfer(q); e != nil {
		t.Fatal(e)
	}
	if s.Wood != 8 || s.Objects[i].Stored != 12 || s.Coins != before.Coins || s.Can != before.Can || s.Stock != before.Stock {
		t.Fatal("conservation or unrelated")
	}
}

func TestInventoryMaximumAndInvalid(t *testing.T) {
	s, ref := inventoryFixture(t)
	q, e := s.PreviewInventoryTransfer(ref, InventoryWithdraw, 8)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.CommitInventoryTransfer(q); e != nil {
		t.Fatal(e)
	}
	i, _ := s.InventoryShed(ref)
	if s.Wood != 20 || s.Objects[i].Stored != 0 {
		t.Fatal("max")
	}
	for _, x := range []struct {
		dir InventoryDirection
		n   int
	}{{InventoryDeposit, 0}, {InventoryDeposit, -1}, {InventoryWithdraw, 1}, {0, 1}, {InventoryDeposit, 21}} {
		old := s.Wood
		st := s.Objects[i].Stored
		if _, e = s.PreviewInventoryTransfer(ref, x.dir, x.n); e == nil || s.Wood != old || s.Objects[i].Stored != st {
			t.Fatal(x, e)
		}
	}
}

func TestInventoryStaleAndIdentity(t *testing.T) {
	mutations := []func(*State, InventoryRef){
		func(s *State, r InventoryRef) { s.Wood-- },
		func(s *State, r InventoryRef) { i, _ := s.InventoryShed(r); s.Objects[i].Stored++ },
		func(s *State, r InventoryRef) {
			i, _ := s.InventoryShed(r)
			s.Objects[i].Foot = s.Objects[i].Foot.Add(0, 1)
		},
		func(s *State, r InventoryRef) { s.Player = world.Vec{X: 0, Y: 0} },
		func(s *State, r InventoryRef) { i, _ := s.InventoryShed(r); s.Objects[i].Kind = Mill },
		func(s *State, r InventoryRef) {
			i, _ := s.InventoryShed(r)
			s.Objects = append(s.Objects, s.Objects[i])
		},
	}
	for n, mut := range mutations {
		s, ref := inventoryFixture(t)
		q, e := s.PreviewInventoryTransfer(ref, InventoryDeposit, 5)
		if e != nil {
			t.Fatal(e)
		}
		mut(s, ref)
		before := *s
		before.Objects = append([]Object(nil), s.Objects...)
		if e = s.CommitInventoryTransfer(q); e == nil {
			t.Fatalf("%d accepted stale", n)
		}
		if !reflect.DeepEqual(before, *s) {
			t.Fatalf("%d mutated on refusal", n)
		}
	}
}

func TestInventoryBoundaryAndOverflow(t *testing.T) {
	s, ref := inventoryFixture(t)
	i, _ := s.InventoryShed(ref)
	door := s.Objects[i].Door().Center()
	s.Player = world.Vec{X: door.X + 25, Y: door.Y}
	if _, e := s.PreviewInventoryTransfer(ref, InventoryDeposit, 1); e != nil {
		t.Fatal(e)
	}
	s.Player.X += .01
	if _, e := s.PreviewInventoryTransfer(ref, InventoryDeposit, 1); e == nil {
		t.Fatal("out of range")
	}
	s.Player = world.Vec{X: math.NaN(), Y: 0}
	if _, e := s.PreviewInventoryTransfer(ref, InventoryDeposit, 1); e == nil {
		t.Fatal("NaN")
	}
	s.Player = door
	s.Objects[i].Stored = int(^uint(0) >> 1)
	if _, e := s.PreviewInventoryTransfer(ref, InventoryDeposit, 1); e == nil {
		t.Fatal("overflow")
	}
	if e := s.CommitInventoryTransfer(InventoryQuote{}); e == nil {
		t.Fatal("forged quote")
	}
}

func TestInventoryQuoteCannotBeEditedOrReused(t *testing.T) {
	s, ref := inventoryFixture(t)
	q, e := s.PreviewInventoryTransfer(ref, InventoryDeposit, 5)
	if e != nil {
		t.Fatal(e)
	}
	q.Amount = 4
	if e = s.CommitInventoryTransfer(q); e == nil {
		t.Fatal("edited quote accepted")
	}
	if s.Wood != 12 {
		t.Fatal("edited quote mutated state")
	}
	q, e = s.PreviewInventoryTransfer(ref, InventoryDeposit, 5)
	if e != nil {
		t.Fatal(e)
	}
	q.Direction = InventoryWithdraw
	if e = s.CommitInventoryTransfer(q); e == nil {
		t.Fatal("edited direction accepted")
	}
	i, _ := s.InventoryShed(ref)
	s.Objects[i].Herd = []Animal{}
	q, e = s.PreviewInventoryTransfer(ref, InventoryDeposit, 5)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.CommitInventoryTransfer(q); e != nil {
		t.Fatalf("empty non-nil witness: %v", e)
	}
}

func TestInventoryDoorWithdrawalIsAdviceNotRemoteAuthority(t *testing.T) {
	s, ref := inventoryFixture(t)
	quote, err := s.PreviewInventoryTransfer(ref, InventoryWithdraw, 1)
	if err != nil {
		t.Fatal(err)
	}
	i, _ := s.InventoryShed(ref)
	s.Player = StarterPosition().Center()
	at, oldWood, oldStored := s.Player, s.Wood, s.Objects[i].Stored
	if !s.CanWithdrawAtInventoryDoor(ref, 1) || s.CanWithdrawAtInventoryDoor(ref, 9) || s.CanWithdrawAtInventoryDoor(ref, 0) {
		t.Fatal("future warehouse advice did not reflect exact amount")
	}
	if _, err := s.PreviewInventoryTransfer(ref, InventoryWithdraw, 1); err != ErrInventoryRange {
		t.Fatal("the real transfer still requires player in range", err)
	}
	if err := s.CommitInventoryTransfer(quote); err != ErrInventoryRange || s.Player != at || s.Wood != oldWood || s.Objects[i].Stored != oldStored {
		t.Fatal("read-only advice allowed remote transfer or changed the world", err)
	}
	s.Wood = int(^uint(0) >> 1)
	if s.CanWithdrawAtInventoryDoor(ref, 1) {
		t.Fatal("advice missed the same overflow checked during an actual withdrawal")
	}
	s.Wood = oldWood
	s.Objects = append(s.Objects, Object{Kind: Fence, Foot: s.Objects[i].Door()})
	s.mark(len(s.Objects) - 1)
	if s.CanWithdrawAtInventoryDoor(ref, 1) {
		t.Fatal("advice promised a blocked warehouse entrance")
	}
}
