package river

import (
	"errors"
	"reflect"
	"testing"

	fx "cozyfarm.local/golang/internal/testfixture/interior"
	"cozyfarm.local/golang/internal/world"
)

func enterTestInterior(t *testing.T) *State {
	t.Helper()
	fx.Activate(t)
	s := New()
	s.Player = s.Objects[0].Door().Add(1, 0).Center()
	if s.EnterInterior() {
		t.Fatal("entered from sleep stance")
	}
	s.Player = s.Objects[0].Door().Center()
	before := s.Minutes
	if !s.EnterInterior() || s.Version != InteriorSaveVersion || s.Minutes != before || !s.NearInteriorExit() {
		t.Fatal("door enter failed")
	}
	return s
}
func commitInterior(t *testing.T, s *State, req InteriorRequest) EconomyEvent {
	t.Helper()
	ticket, err := s.PreviewInterior(req)
	if err != nil {
		t.Fatal(req, err)
	}
	event, err := s.CommitInterior(ticket)
	if err != nil {
		t.Fatal(req, err)
	}
	if _, err = s.CommitInterior(ticket); !errors.Is(err, ErrInteriorStale) {
		t.Fatal("duplicate", err)
	}
	return event
}
func TestInteriorPortalAndStockAtomic(t *testing.T) {
	s := enterTestInterior(t)
	before := s.Coins
	// 36 stacks of seeds, fully occupied.
	s.Economy.Bag = map[FarmItem]int{SeedItem(CropWheat): BagSlots * StackLimit}
	bag := s.BagQty(SeedItem(CropWheat))
	ev := commitInterior(t, s, InteriorRequest{Operation: InteriorBuy, Decor: "test.bed"})
	if ev.Sequence != 1 || s.Coins != before-12 || s.InteriorStock("test.bed") != 1 || s.BagQty(SeedItem(CropWheat)) != bag {
		t.Fatal("stock purchase mixed inventory")
	}
	p := InteriorRequest{Operation: InteriorPlace, Decor: "test.bed", X: 48, Y: 64}
	ticket, err := s.PreviewInterior(p)
	if err != nil {
		t.Fatal(err)
	}
	ticket.Cancel()
	if _, err = s.CommitInterior(ticket); !errors.Is(err, ErrInteriorStale) || s.InteriorStock("test.bed") != 1 {
		t.Fatal("cancel changed stock")
	}
	ev = commitInterior(t, s, p)
	if ev.Transaction.EventKind != EventDecorPlaced || len(s.InteriorPlacements()) != 1 || s.InteriorStock("test.bed") != 0 || s.Interior.NextPlacementID != 1 {
		t.Fatal("place")
	}
	o := s.InteriorPlacements()[0]
	if _, err = s.PreviewInterior(InteriorRequest{Operation: InteriorMove, PlacementID: o.ID, X: 80, Y: 64}); err != nil {
		t.Fatal(err)
	}
	ev = commitInterior(t, s, InteriorRequest{Operation: InteriorMove, PlacementID: o.ID, X: 80, Y: 64})
	if len(s.InteriorPlacements()) != 1 || s.InteriorPlacements()[0].ID != o.ID || s.InteriorStock("test.bed") != 0 {
		t.Fatal("move duplicated stock")
	}
	ev = commitInterior(t, s, InteriorRequest{Operation: InteriorReclaim, PlacementID: o.ID})
	if len(s.InteriorPlacements()) != 0 || s.InteriorStock("test.bed") != 1 || s.Interior.NextPlacementID != 1 || ev.Sequence != 4 {
		t.Fatal("reclaim")
	}
	if !s.LeaveInterior() || s.Version != InteriorSaveVersion || s.InInterior() || s.Player != s.Objects[0].Door().Center() {
		t.Fatal("exit")
	}
	if !s.EnterInterior() || s.InteriorStock("test.bed") != 1 || !s.LeaveInterior() {
		t.Fatal("reenter")
	}
	s.Player = FarmTownGate().Center()
	if !s.TryTravel() || s.Version != InteriorSaveVersion {
		t.Fatal("town with furniture")
	}
	s.Player = TownExit().Center()
	if !s.TryTravel() || s.Version != InteriorSaveVersion || s.InteriorStock("test.bed") != 1 {
		t.Fatal("town return")
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}
func TestInteriorCollisionPlacementRouteAndStale(t *testing.T) {
	s := enterTestInterior(t)
	commitInterior(t, s, InteriorRequest{Operation: InteriorBuy, Decor: "test.chair"})
	commitInterior(t, s, InteriorRequest{Operation: InteriorBuy, Decor: "test.bed"})
	before := cloneInterior(s.Interior)
	seq := s.Economy.TransactionSeq
	for _, req := range []InteriorRequest{
		{Operation: InteriorPlace, Decor: "test.bed", X: 81, Y: 64},    // large snap
		{Operation: InteriorPlace, Decor: "test.chair", X: 96, Y: 144}, // reserved exit
		{Operation: InteriorPlace, Decor: "test.bed", X: 16, Y: 16},    // wall
		{Operation: InteriorPlace, Decor: "test.chair", X: 81, Y: 84},  // 4px snap
	} {
		if _, err := s.PreviewInterior(req); err == nil {
			t.Fatal("invalid placement", req)
		}
	}
	if !reflect.DeepEqual(before, s.Interior) || s.Economy.TransactionSeq != seq {
		t.Fatal("preview mutated")
	}
	q, err := s.PreviewInterior(InteriorRequest{Operation: InteriorPlace, Decor: "test.chair", X: 64, Y: 88})
	if err != nil {
		t.Fatal(err)
	}
	s.MoveInterior(4, 0)
	if _, err = s.CommitInterior(q); !errors.Is(err, ErrInteriorStale) {
		t.Fatal("moved feet allowed stale", err)
	}
	commitInterior(t, s, InteriorRequest{Operation: InteriorPlace, Decor: "test.bed", X: 64, Y: 80})
	if _, err = s.PreviewInterior(InteriorRequest{Operation: InteriorPlace, Decor: "test.chair", X: 64, Y: 80}); err == nil {
		t.Fatal("overlap")
	}
	v := world.Vec{X: 64, Y: 84}
	if s.InteriorFits(v) {
		t.Fatal("feet accepted solid")
	}
	// Actual swept segment cannot tunnel through the bed.
	s.Interior.Visit.Position = world.Vec{X: 64, Y: 100}
	s.MoveInterior(0, -48)
	if s.InteriorPosition() != (world.Vec{X: 64, Y: 100}) {
		t.Fatal("sweep tunneled")
	}
	// Simulate a malformed saved local position. Only the feet are repaired;
	// placement IDs and stock must survive unchanged.
	saved := s.InteriorPlacements()
	s.Interior.Visit.Position = v
	if err = s.Validate(); err == nil {
		t.Fatal("accepted invalid live position")
	}
	if err = s.ValidateLoaded(); err != nil || !s.NearInteriorExit() || !reflect.DeepEqual(saved, s.InteriorPlacements()) {
		t.Fatal("safe spawn recovery", err)
	}
}
func TestInteriorActuallyRejectsClosedRoute(t *testing.T) {
	s := enterTestInterior(t)
	// Narrow barrier partitions the room while retaining the door clear itself.
	// Keep player above the proposed barrier; attempt closing its final gap.
	for i := 0; i < 10; i++ {
		commitInterior(t, s, InteriorRequest{Operation: InteriorBuy, Decor: "test.chair"})
	}
	s.Interior.Visit.Position = world.Vec{X: 96, Y: 64}
	for x := 24; x <= 168; x += 16 {
		req := InteriorRequest{Operation: InteriorPlace, Decor: "test.chair", X: x, Y: 112}
		q, err := s.PreviewInterior(req)
		if x == 168 {
			if !errors.Is(err, ErrInteriorBlocked) {
				t.Fatal("last barrier did not block route", err)
			}
			if s.InteriorStock(req.Decor) != 1 {
				t.Fatal("blocked consumed stock")
			}
		} else {
			if err != nil {
				t.Fatal(x, err)
			}
			if _, err = s.CommitInterior(q); err != nil {
				t.Fatal(x, err)
			}
		}
	}
}

func TestInteriorStockCapAndChangedWalletFailClosed(t *testing.T) {
	s := enterTestInterior(t)
	// Existing wallet limit, no artificial currency or item grant.
	buy, err := s.PreviewInterior(InteriorRequest{Operation: InteriorBuy, Decor: "test.chair"})
	if err != nil {
		t.Fatal(err)
	}
	s.Coins--
	if _, err = s.CommitInterior(buy); err == nil || s.InteriorStock("test.chair") != 0 || s.Economy.TransactionSeq != 0 {
		t.Fatal("stale balance bought")
	}
	commitInterior(t, s, InteriorRequest{Operation: InteriorBuy, Decor: "test.chair"})
	ev := commitInterior(t, s, InteriorRequest{Operation: InteriorPlace, Decor: "test.chair", X: 64, Y: 88})
	if ev.Transaction.SourceID != "interior:2:test.chair:1" || ev.Transaction.EventKind != EventDecorPlaced {
		t.Fatal("event identity", ev)
	}
	s.Interior.Stock["test.chair"] = interiorStockLimit
	before := cloneInterior(s.Interior)
	seq := s.Economy.TransactionSeq
	if _, err = s.PreviewInterior(InteriorRequest{Operation: InteriorReclaim, PlacementID: 1}); !errors.Is(err, ErrInteriorStock) {
		t.Fatal("stock overflow", err)
	}
	if !reflect.DeepEqual(before, s.Interior) || s.Economy.TransactionSeq != seq {
		t.Fatal("overflow lost decor")
	}
	s.Version = 1
	if err = s.Validate(); err == nil {
		t.Fatal("interior silently accepted old version")
	}
}
