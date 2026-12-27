package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

// Synthetic geometry isolates feed-domain behavior on the exact #43
// baseline. The common building lane tests real Place/Move/Return and save
// with the integrated Silo registry; these fixtures never bypass that gate
// in production.
func siloFixture(t *testing.T, n int) (*State, int) {
	t.Helper()
	s := cleanPastureFixture(t)
	// Remove existing animals from the measurement, not from a user save.
	for i := range s.Objects {
		if s.Objects[i].Kind.Pen() {
			s.Objects[i].Herd = nil
			s.Objects[i].Feed = 0
		}
	}
	s.Silo = &SiloReserve{}
	pos := At(90, 130)
	i := len(s.Objects)
	s.Objects = append(s.Objects, Object{Kind: Silo, Foot: pos})
	if n > 1 {
		s.Objects = append(s.Objects, Object{Kind: Silo, Foot: At(90, 132)})
	}
	s.Player = pos.Add(1, 0).Center()
	return s, i
}

func siloPenFixture(s *State, kind Kind, foot Cell, n int) int {
	o := Object{Kind: kind, Foot: foot}
	for range n {
		s.NextAnimal++
		o.Herd = append(o.Herd, Animal{ID: s.NextAnimal})
	}
	if n > 4 {
		s.NextPenID++
		o.Pen = &PenMeta{ID: s.NextPenID, Schema: PenMetaSchema, Mode: PenCustom, Level: (n + 3) / 4}
	}
	i := len(s.Objects)
	s.Objects = append(s.Objects, o)
	return i
}
func siloBytes(t *testing.T, s *State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func siloAction(t *testing.T, s *State, i int, a SiloAction, n int) {
	t.Helper()
	q, err := s.BeginSiloAction(i, a, n)
	if err != nil {
		t.Fatalf("begin %v %d: %v, %+v", a, n, err, s.QuoteSiloAction(i, a, n))
	}
	if _, err = s.CommitSiloAction(q); err != nil {
		t.Fatal(err)
	}
}

func TestSiloCapacityAndManualTransfers(t *testing.T) {
	s, i := siloFixture(t, 1)
	if v := s.SiloView(i); v.Auto || !v.Near || v.Placed != 1 || v.Capacity != 120 || v.Reserve != 0 || v.DepositMax != 9 || v.WithdrawMax != 0 {
		t.Fatalf("initial view %+v", v)
	}
	before := siloBytes(t, s)
	q := s.QuoteSiloAction(i, SiloDeposit, 8)
	ticket, err := s.BeginSiloAction(i, SiloDeposit, 8)
	if err != nil || q != ticket.Quote() || !q.Enabled || !bytes.Equal(before, siloBytes(t, s)) {
		t.Fatalf("read-only quote/intent: %+v %v", q, err)
	}
	alias := *ticket
	seq := s.Economy.TransactionSeq
	coins, wood := s.Coins, s.Wood
	if _, err = s.CommitSiloAction(ticket); err != nil || s.Silo.Rations != 8 || s.BagQty(RationItem) != 1 || s.Economy.TransactionSeq != seq+1 || s.Coins != coins || s.Wood != wood {
		t.Fatalf("deposit %v", err)
	}
	after := siloBytes(t, s)
	if _, err = s.CommitSiloAction(&alias); !errors.Is(err, ErrSiloStale) || !bytes.Equal(after, siloBytes(t, s)) {
		t.Fatal("deposit replay", err)
	}
	siloAction(t, s, i, SiloWithdraw, 3)
	if s.Silo.Rations != 5 || s.BagQty(RationItem) != 4 {
		t.Fatal("withdraw failed conservation")
	}
	siloAction(t, s, i, SiloToggleAuto, 0)
	if !s.Silo.Auto {
		t.Fatal("toggle did not set Auto")
	}
	cancel, err := s.BeginSiloAction(i, SiloToggleAuto, 0)
	if err != nil {
		t.Fatal(err)
	}
	cancel.Cancel()
	after = siloBytes(t, s)
	if _, err = s.CommitSiloAction(cancel); !errors.Is(err, ErrSiloStale) || !bytes.Equal(after, siloBytes(t, s)) {
		t.Fatal("cancel replay", err)
	}
	siloAction(t, s, i, SiloToggleAuto, 0)
	if s.Silo.Auto {
		t.Fatal("toggle did not clear Auto")
	}

	// Exact quantity only; never partially satisfy a disabled transfer.
	s.Silo.Rations = 119
	s.Economy.Bag[RationItem] = 10
	after = siloBytes(t, s)
	if q := s.QuoteSiloAction(i, SiloDeposit, 2); q.Enabled || q.Reason != SiloActionCapacity {
		t.Fatalf("full silo quote %+v", q)
	}
	if tk, e := s.BeginSiloAction(i, SiloDeposit, 2); tk != nil || !errors.Is(e, ErrSiloUnavailable) || !bytes.Equal(after, siloBytes(t, s)) {
		t.Fatal("full silo mutated")
	}
	siloAction(t, s, i, SiloDeposit, 1)
	if s.Silo.Rations != 120 || s.BagQty(RationItem) != 9 {
		t.Fatal("exact-cap deposit")
	}
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): BagSlots * StackLimit}
	after = siloBytes(t, s)
	if q := s.QuoteSiloAction(i, SiloWithdraw, 1); q.Enabled || q.Reason != SiloActionBag {
		t.Fatalf("full bag quote %+v", q)
	}
	if tk, e := s.BeginSiloAction(i, SiloWithdraw, 1); tk != nil || !errors.Is(e, ErrSiloUnavailable) || !bytes.Equal(after, siloBytes(t, s)) {
		t.Fatal("full bag mutated")
	}
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): (BagSlots - 1) * StackLimit, RationItem: StackLimit - 2}
	siloAction(t, s, i, SiloWithdraw, 2)
	if s.Silo.Rations != 118 || s.BagQty(RationItem) != StackLimit {
		t.Fatal("exact stack withdraw")
	}
}

func TestSiloTicketStaleness(t *testing.T) {
	for _, name := range []string{"door", "layout", "bag", "reserve", "toggle", "capacity", "minute", "reload", "town", "interior"} {
		t.Run(name, func(t *testing.T) {
			s, i := siloFixture(t, 1)
			s.Silo.Rations = 5
			tk, err := s.BeginSiloAction(i, SiloDeposit, 1)
			if err != nil {
				t.Fatal(err)
			}
			target := s
			switch name {
			case "door":
				s.Player = At(90, 120).Center()
			case "layout":
				s.structureEpoch++
			case "bag":
				s.Economy.Bag[StoneItem]++ // exact bag payment precondition, even same ration count
			case "reserve":
				s.Silo.Rations++
			case "toggle":
				s.Silo.Auto = true
			case "capacity":
				s.Objects = append(s.Objects, Object{Kind: Silo, Foot: At(91, 130)})
			case "minute":
				s.Minutes++
			case "reload":
				var next State
				if err = json.Unmarshal(siloBytes(t, s), &next); err != nil {
					t.Fatal(err)
				}
				target = &next
			case "town":
				s.TownVisit = &TownVisit{}
			case "interior":
				s.Interior = &HouseInterior{Visit: &InteriorVisit{}}
			}
			before := siloBytes(t, target)
			if _, err = target.CommitSiloAction(tk); err == nil || !bytes.Equal(before, siloBytes(t, target)) {
				t.Fatalf("stale transfer mutated state %v", err)
			}
		})
	}
}

func TestSiloRangesOverlapAndManualForecast(t *testing.T) {
	s, i := siloFixture(t, 2)
	// Pen door 24 tiles from first silo, 26 from second; next is 25/27.
	a := siloPenFixture(s, Coop, At(90, 106), 4)
	b := siloPenFixture(s, Barn, At(90, 105), 4)
	overlap := siloPenFixture(s, Coop, At(90, 120), 4)
	// Require only 1 ration: two occupied stores and one existing ration.
	s.Objects[overlap].Herd[0].Goods = 3
	s.Objects[overlap].Herd[1].Goods = 3
	s.Objects[overlap].Feed = 1
	s.Silo.Rations = 5
	if v := s.PenSiloForecast(a); !v.Covered || v.Auto || v.Need != 4 || v.Delivery != 0 {
		t.Fatalf("inclusive 24 %+v", v)
	}
	if v := s.PenSiloForecast(b); v.Covered || v.Need != 4 || v.Delivery != 0 {
		t.Fatalf("exclusive 25 %+v", v)
	}
	if v := s.PenSiloForecast(overlap); !v.Covered || v.Need != 1 || v.Delivery != 0 {
		t.Fatalf("overlap %+v", v)
	}
	siloAction(t, s, i, SiloToggleAuto, 0)
	before := siloBytes(t, s)
	if v := s.PenSiloForecast(a); v.Delivery != 4 || v.Unmet != 0 {
		t.Fatalf("coverage %+v", v)
	}
	if v := s.PenSiloForecast(overlap); v.Delivery != 1 || v.Unmet != 0 {
		t.Fatalf("overlap allocation %+v", v)
	}
	if v := s.PenSiloForecast(b); v.Delivery != 0 || v.Unmet != 4 {
		t.Fatalf("out-of-range %+v", v)
	}
	v := s.SiloView(i)
	if v.CoveredNeed != 5 || v.NextDelivery != 5 || v.Unmet != 0 || v.CoveredPens != 2 || v.CoveredHerd != 8 || v.Placed != 2 || v.Capacity != 240 {
		t.Fatalf("global view %+v", v)
	}
	if q := s.NextPenDawn(a); q.Producing != 4 || q.NeedsFeed != 0 || s.PlanPenFeed(a).ForDawn != 0 {
		t.Fatalf("actual projected forecast %+v", q)
	}
	if q := s.NextPenDawn(overlap); q.Producing != 2 || q.Full != 2 || q.NeedsFeed != 0 {
		t.Fatalf("full storage skip %+v", q)
	}
	if !bytes.Equal(before, siloBytes(t, s)) {
		t.Fatal("preview mutated durable data")
	}
	bag := s.BagQty(RationItem)
	s.Advance(s.NextDawnDay()*Day + 360 - s.Minutes)
	if s.Silo.Rations != 0 || s.BagQty(RationItem) != bag || s.Objects[a].Feed != 0 || s.Objects[overlap].Feed != 0 {
		t.Fatal("automatic delivery did not consume exact reserve/shortage")
	}
	if q := s.PenCollection(a); q.ProductOnHand != 4 {
		t.Fatal(q)
	}
	if q := s.PenCollection(b); q.ProductOnHand != 0 {
		t.Fatal(q)
	}
	if q := s.PenCollection(overlap); q.ProductOnHand != 8 {
		t.Fatal(q)
	}
	after := siloBytes(t, s)
	s.settleFarm()
	if !bytes.Equal(after, siloBytes(t, s)) {
		t.Fatal("same dawn replayed")
	}
}

func TestSiloFairShortageAndAwayCare(t *testing.T) {
	s, i := siloFixture(t, 1)
	a := siloPenFixture(s, Coop, At(90, 120), 8)
	b := siloPenFixture(s, Barn, At(90, 122), 12)
	s.Silo.Auto = true
	s.Silo.Rations = 3
	va, vb := s.PenSiloForecast(a), s.PenSiloForecast(b)
	if va.Delivery+vb.Delivery != 3 || va.Delivery < 1 || vb.Delivery < 1 || va.Delivery > 2 || vb.Delivery > 2 {
		t.Fatalf("not round robin %v/%v", va, vb)
	}
	// Rotate over two consecutive days with one ration: both pens get one.
	s.Silo.Rations = 1
	idA, idB := s.Objects[a].Herd[0].ID, s.Objects[b].Herd[0].ID
	wins := map[int]int{}
	for d := 0; d < 2; d++ {
		s.Silo.Rations = 1
		aa, bb := s.PenSiloForecast(a), s.PenSiloForecast(b)
		if aa.Delivery+bb.Delivery != 1 {
			t.Fatal("lost ration")
		}
		winner := idA
		if bb.Delivery == 1 {
			winner = idB
		}
		wins[winner]++
		if d == 0 {
			s.TownVisit = &TownVisit{}
		} else {
			s.Interior = &HouseInterior{Visit: &InteriorVisit{}}
		}
		if q := s.QuoteSiloAction(i, SiloWithdraw, 1); q.Enabled || q.Reason != SiloActionFar {
			t.Fatal("away silo action unexpectedly available")
		}
		bag := s.BagQty(RationItem)
		s.Advance(s.NextDawnDay()*Day + 360 - s.Minutes)
		if s.Silo.Rations != 0 || s.BagQty(RationItem) != bag {
			t.Fatal("away care lost feed")
		}
		s.TownVisit = nil
		s.Interior = nil
		if s.CollectPenYield(a).Taken() != aa.Delivery || s.CollectPenYield(b).Taken() != bb.Delivery {
			t.Fatal("actual away yield differed from prediction")
		}
	}
	if wins[idA] != 1 || wins[idB] != 1 {
		t.Fatalf("daily start didn't rotate %v", wins)
	}
}

func TestSiloDawnFourteenDayConservation(t *testing.T) {
	s, index := siloFixture(t, 1)
	a := siloPenFixture(s, Coop, At(90, 120), 12)
	b := siloPenFixture(s, Barn, At(90, 122), 4)
	// Both pens have no enclosing rails in this synthetic fixture. Care
	// must not depend on Capacity or available geometry.
	s.Economy.Bag[RationItem] = 132
	siloAction(t, s, index, SiloDeposit, 120)
	siloAction(t, s, index, SiloToggleAuto, 0)
	idsA, idsB := slices.Clone(s.Objects[a].Herd), slices.Clone(s.Objects[b].Herd)
	reserve, bag, consumed, products, fullDays, emptyDays := 120, 12, 0, 0, 0, 0
	for day := 1; day <= 14; day++ {
		if day == 11 {
			// Explicit manual fill stays separate from silo consume.
			n := s.FeedPen(a)
			if n != 12 {
				t.Fatal("explicit manual feed", n)
			}
			bag -= n
		}
		pa, pb := s.PenSiloForecast(a), s.PenSiloForecast(b)
		fa, fb := s.NextPenDawn(a), s.NextPenDawn(b)
		if pa.Delivery+pb.Delivery > reserve || pa.Delivery > pa.Need || pb.Delivery > pb.Need {
			t.Fatal("invalid projection")
		}
		if fa.Full+fb.Full == 16 {
			fullDays++
		}
		if fa.NeedsFeed+fb.NeedsFeed == 16 {
			emptyDays++
		}
		reserve -= pa.Delivery + pb.Delivery
		consumed += fa.Producing + fb.Producing
		s.Advance(s.NextDawnDay()*Day + 360 - s.Minutes)
		if s.Silo.Rations != reserve || s.BagQty(RationItem) != bag {
			t.Fatalf("day %d reserve or bag balance", day)
		}
		if day >= 4 {
			products += s.CollectPenYield(a).Taken() + s.CollectPenYield(b).Taken()
		}
	}
	if products != consumed || products != 132 || reserve != 0 || bag != 0 || fullDays != 1 || emptyDays < 1 {
		t.Fatalf("conservation products=%d consumed=%d reserve=%d bag=%d full/empty=%d/%d", products, consumed, reserve, bag, fullDays, emptyDays)
	}
	if !slices.Equal(s.Objects[a].Herd, idsA) || !slices.Equal(s.Objects[b].Herd, idsB) {
		t.Fatal("herd identity or remaining goods changed")
	}
}

func TestSiloValidationAndReturnCapacity(t *testing.T) {
	s, i := siloFixture(t, 2)
	s.Silo.Rations = 121
	if s.ValidateSilo() != nil || s.CanReturnSilo() {
		t.Fatal("121 cannot be held by remaining silo")
	}
	s.Silo.Rations = 120
	if !s.CanReturnSilo() {
		t.Fatal("120 fits the remaining silo")
	}
	s.Objects = s.Objects[:i+1]
	if s.SiloCapacity() != 120 || s.CanReturnSilo() {
		t.Fatal("last nonempty silo can't return")
	}
	s.Silo.Rations = 0
	if !s.CanReturnSilo() {
		t.Fatal("last empty silo can return")
	}
	s.Objects = s.Objects[:i]
	if s.CanReturnSilo() || s.SiloCapacity() != 0 || s.ValidateSilo() != nil {
		t.Fatal("no placed silo")
	}
	s.Stock[Silo] = 1
	if s.SiloCapacity() != 0 {
		t.Fatal("unplaced stock adds capacity")
	}
	s.Silo = nil
	if s.ValidateSilo() == nil {
		t.Fatal("new stock lacks marker")
	}
	s.Stock[Silo] = 0
	if s.ValidateSilo() != nil {
		t.Fatal("legacy nil marker rejected")
	}
	s.Silo = &SiloReserve{Rations: 1}
	if s.ValidateSilo() == nil {
		t.Fatal("reserve without capacity")
	}
	s.Silo.Rations = -1
	if s.ValidateSilo() == nil {
		t.Fatal("negative reserve accepted")
	}
}

func TestSiloZeroDemandPensDoNotBiasRotation(t *testing.T) {
	s, _ := siloFixture(t, 1)
	a := siloPenFixture(s, Coop, At(90, 110), 4)
	b := siloPenFixture(s, Coop, At(90, 111), 4)
	// Five additional covered pens are full. They stay in the projection
	// but may not bias the rotated first ration toward either hungry pen.
	for c := 112; c <= 116; c++ {
		i := siloPenFixture(s, Coop, At(90, c), 4)
		for j := range s.Objects[i].Herd {
			s.Objects[i].Herd[j].Goods = 3
		}
	}
	s.Silo.Auto = true
	s.Silo.Rations = 1
	for d := 1; d <= 4; d++ {
		var qa, qb int
		for _, e := range s.siloDawnPlan(d) {
			if e.index == a {
				qa = e.delivery
			}
			if e.index == b {
				qb = e.delivery
			}
		}
		if qa+qb != 1 || qa != (1-d%2) || qb != d%2 {
			t.Fatalf("biased day %d allocation %d/%d", d, qa, qb)
		}
	}
}

func TestSiloServiceReachRequiresRealSweep(t *testing.T) {
	s, i := siloFixture(t, 1)
	d := s.Objects[i].Door()
	// At 24px both endpoints are valid but a one-tile fence post can
	// interrupt the actual grounded sweep. The old pure distance check
	// incorrectly allowed a deposit through the fence.
	s.Player = d.Center().Add(world.Vec{X: 24})
	if !s.Fits(s.Player) || !s.Fits(d.Center()) || !s.routeEdge(s.Player, d.Center()) || !s.SiloView(i).Near {
		t.Fatal("fixture has no clear legal reach")
	}
	before := siloBytes(t, s)
	if q := s.QuoteSiloAction(i, SiloDeposit, 1); !q.Enabled || !bytes.Equal(before, siloBytes(t, s)) {
		t.Fatal("clear legal quote unavailable or mutating")
	}
	rail := d.Add(0, 1)
	s.Stock[Fence]++
	if e := s.Place(Object{Kind: Fence, Foot: rail}, -1, true); e != "" {
		t.Fatal("place isolated fence", e)
	}
	if !s.Fits(s.Player) || !s.Fits(d.Center()) || s.routeEdge(s.Player, d.Center()) {
		t.Fatal("fixture must block sweep between individually free endpoints")
	}
	before = siloBytes(t, s)
	if q := s.QuoteSiloAction(i, SiloDeposit, 1); q.Enabled || q.Reason != SiloActionFar || !bytes.Equal(before, siloBytes(t, s)) {
		t.Fatalf("through-rail interaction accepted: %+v", q)
	}
	if !s.Remove(s.Index(rail)) {
		t.Fatal("remove isolated fence")
	}
	s.Player = d.Center().Add(world.Vec{X: 26})
	if !s.Fits(s.Player) || !s.routeEdge(s.Player, d.Center()) || s.SiloView(i).Near {
		t.Fatal("beyond reach accepted")
	}
	s.Player = d.Center()
	if q := s.QuoteSiloAction(i, SiloDeposit, 1); !q.Enabled {
		t.Fatalf("exact door quote unavailable: %+v", q)
	}
}

// Real placed buildings prove that separated service panels are two views
// of one pool and a union of coverage, never independent food accounts.
func TestSiloSharedViewsAndMoveUnion(t *testing.T) {
	s := cleanPastureFixture(t)
	for i := len(s.Objects) - 1; i >= 3; i-- {
		if s.Objects[i].Kind.Pen() {
			s.detachObject(i)
		}
	}
	place := func(kind Kind, foot Cell) int {
		t.Helper()
		s.Coins += 1000
		if s.Acquire(kind, false) != "Đã thêm vào kho xây dựng" {
			t.Fatal("buy", kind)
		}
		if reason := s.Place(Object{Kind: kind, Foot: foot}, -1, true); reason != "" {
			t.Fatal("place", kind, foot, reason)
		}
		return s.Index(foot)
	}
	a := place(Silo, At(76, 112))
	b := place(Silo, At(76, 132))
	pa := place(Coop, At(82, 122))
	pb := place(Coop, At(90, 130))
	for _, i := range []int{pa, pb} {
		s.NextAnimal++
		s.Objects[i].Herd = []Animal{{ID: s.NextAnimal}}
	}
	s.Player = s.Objects[a].Door().Center()
	siloAction(t, s, a, SiloDeposit, 5)
	siloAction(t, s, a, SiloToggleAuto, 0)
	va := s.SiloView(a)
	s.Player = s.Objects[b].Door().Center()
	vb := s.SiloView(b)
	if va != vb || !va.Near || va.Reserve != 5 || va.Capacity != 240 || !va.Auto || va.CoveredPens != 2 || va.CoveredHerd != 2 || va.NextDelivery != 2 {
		t.Fatalf("shared union %+v vs %+v", va, vb)
	}
	if reason := s.Place(Object{Kind: Silo, Foot: At(72, 110)}, b, true); reason != "" {
		t.Fatal("move", reason)
	}
	s.Player = s.Objects[b].Door().Center()
	v := s.SiloView(b)
	if v.Reserve != 5 || v.Capacity != 240 || !v.Auto || v.CoveredPens != 1 || v.NextDelivery != 1 || !s.PenSiloForecast(pa).Covered || s.PenSiloForecast(pb).Covered {
		t.Fatalf("move changed pool or wrong union %+v", v)
	}
	s.TownVisit = &TownVisit{}
	bag := s.BagQty(RationItem)
	s.Advance(s.NextDawnDay()*Day + 360 - s.Minutes)
	if s.Silo.Rations != 4 || s.BagQty(RationItem) != bag || s.Objects[pa].Herd[0].Goods != 1 || s.Objects[pb].Herd[0].Goods != 0 {
		t.Fatal("away dawn failed union or duplicate allocation")
	}
}
