package river

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"testing"

	rc "cozyfarm.local/golang/content/river"
)

func residentCounter(t *testing.T, s *State, service string) {
	t.Helper()
	for _, f := range rc.Active().Town.Fixtures {
		if f.Service == service && f.Approach != nil {
			s.Player = townCell(*f.Approach).Center()
			if s.NearbyTownService() != service {
				t.Fatal("counter not reachable")
			}
			return
		}
	}
	t.Fatal("counter not present")
}
func residentGreet(t *testing.T, s *State, id string) {
	t.Helper()
	f := s.TownLife(0, false)
	for i := 0; i < f.Count; i++ {
		a := f.Actors[i]
		if a.ID == id && a.Opacity == 1 {
			s.Player = a.Pos
			if got, first := s.GreetResident(0); got != id || !first {
				t.Fatalf("greet %q: %q %t", id, got, first)
			}
			return
		}
	}
	t.Fatalf("resident %q unavailable at test hour", id)
}
func residentStateOffer(t *testing.T) (*State, ResidentOrderOffer) {
	t.Helper()
	s := lifeTown(t)
	s.Minutes = 720
	residentCounter(t, s, "seed_shop")
	if id, first := s.MeetResidentAtCounter(); id != "lien" || !first {
		t.Fatal("real seed merchant not met")
	}
	if err := s.RefreshResidentOrders(); err != nil {
		t.Fatal(err)
	}
	if len(s.ResidentOffers()) != 1 {
		t.Fatalf("expected lien's offer: %+v", s.ResidentOffers())
	}
	o := s.ResidentOffers()[0]
	residentCounter(t, s, "produce_market")
	s.Economy.Bag = map[FarmItem]int{}
	for _, n := range o.Needs {
		s.Economy.Bag[n.Item] = n.Quantity
	}
	return s, o
}
func TestResidentOrderStateRealMeetingsAndNoDrawMutation(t *testing.T) {
	s := New()
	if id, first := s.GreetResident(0); id != "" || first {
		t.Fatal("farm greeting")
	}
	if _, first := s.MeetResidentAtCounter(); first {
		t.Fatal("farm counter met")
	}
	if err := s.RefreshResidentOrders(); err != nil || s.Economy.ResidentOrders != nil {
		t.Fatal("view of new farm created progress")
	}
	s.Player = FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("portal")
	}
	s.Minutes = 720
	if s.ResidentMet("tu") {
		t.Fatal("met without interaction")
	}
	f := s.TownLife(0, false)
	for i := 0; i < f.Count; i++ {
		if f.Actors[i].ID == "tu" {
			s.Player = f.Actors[i].Pos
			break
		}
	}
	if s.NearbyResidentGreeting(0) != "tu" || s.ResidentMet("tu") || s.Economy.ResidentOrders != nil {
		t.Fatal("sampling actor changed progress")
	}
	id, first := s.GreetResident(0)
	if id != "tu" || !first || !s.ResidentMet(id) {
		t.Fatal("genuine greeting not recorded")
	}
	if _, first = s.GreetResident(0); first {
		t.Fatal("met twice")
	}
	residentCounter(t, s, "seed_shop")
	if s.NearbyResidentGreeting(0) != "" {
		t.Fatal("greeting stole shop interaction")
	}
	id, first = s.MeetResidentAtCounter()
	if id != "lien" || !first {
		t.Fatal("counter introduction")
	}
	if err := s.RefreshResidentOrders(); err != nil {
		t.Fatal(err)
	}
	if len(s.ResidentOffers()) != 2 {
		t.Fatalf("wrong board: %+v", s.ResidentOffers())
	}
	for _, o := range s.ResidentOffers() {
		if !s.ResidentMet(o.ResidentID) {
			t.Fatal("unmet offer")
		}
	}
	if s.Coins != 100 || s.Economy.TransactionSeq != 0 {
		t.Fatal("meeting granted reward")
	}
	s.Player = TownExit().Center()
	if got, first := s.GreetResident(0); got != "" || first {
		t.Fatal("exit was treated as greeting")
	}
	if s.AtResidentOrderBoard() {
		t.Fatal("exit satisfies board")
	}
}
func TestResidentOrderStateTransactionAndLocation(t *testing.T) {
	s, o := residentStateOffer(t)
	coins := s.Coins
	d := s.BeginResidentDelivery(o.ID)
	if d == nil || !d.Quote().Ready {
		t.Fatal("actual B0 quote not ready")
	}
	// Cancel, no consumption or event.
	d.Cancel()
	if _, err := s.CommitResidentDelivery(d); err == nil || s.Coins != coins || s.Economy.TransactionSeq != 0 {
		t.Fatal("cancel mutated")
	}
	d = s.BeginResidentDelivery(o.ID)
	bag := maps.Clone(s.Economy.Bag)
	s.Player = TownExit().Center()
	if _, err := s.CommitResidentDelivery(d); err == nil || !maps.Equal(bag, s.Economy.Bag) || s.Coins != coins {
		t.Fatal("out-of-range confirm")
	}
	residentCounter(t, s, "produce_market")
	d = s.BeginResidentDelivery(o.ID)
	// A B0 transaction or changed unrelated bag invalidates the state-bound ticket.
	s.Economy.Bag[RationItem] = 1
	if _, err := s.CommitResidentDelivery(d); err == nil || s.Coins != coins || s.Economy.TransactionSeq != 0 {
		t.Fatal("stale wallet accepted")
	}
	delete(s.Economy.Bag, RationItem)
	d = s.BeginResidentDelivery(o.ID)
	if d == nil {
		t.Fatal("fresh quote failed")
	}
	// Forging an exposed copy must not mutate the private ticket/quote.
	exposed := d.Quote()
	exposed.Offer.RewardCoins = 999999
	exposed.Have[0] = 0
	ev, err := s.CommitResidentDelivery(d)
	if err != nil || ev.Transaction.EventKind != EventOrderFulfilled || ev.Transaction.SourceID != o.ID || ev.Transaction.CoinDelta != o.RewardCoins || ev.Sequence != 1 {
		t.Fatalf("wrong commit: %+v, %v", ev, err)
	}
	if s.Coins != coins+o.RewardCoins || s.Economy.TransactionSeq != 1 || !s.ResidentOffers()[0].Fulfilled || s.BeginResidentDelivery(o.ID) != nil {
		t.Fatal("event escaped before fulfilled")
	}
	if _, err := s.CommitResidentDelivery(d); err == nil || s.Economy.TransactionSeq != 1 {
		t.Fatal("replayed ticket")
	}
	for _, n := range o.Needs {
		if s.BagQty(n.Item) != 0 {
			t.Fatal("input not consumed")
		}
	}
	if !s.LocalOrder().Available {
		t.Fatal("legacy order consumed")
	}
	if err := s.ValidateEconomy(); err != nil {
		t.Fatal(err)
	}
}
func TestResidentOrderStateRealB0CapacityAndEscrow(t *testing.T) {
	s, o := residentStateOffer(t)
	// This optional reward is a synthetic catalog snapshot, not a production
	// art claim. Use real State/B0 bag accounting, not the fake wallet.
	s.Economy.ResidentOrders.Book.Offers[0].RewardItem = &LocalOrderLine{CheeseItem, 1}
	s.Economy.Bag = map[FarmItem]int{}
	s.Economy.Shipping[o.Needs[0].Item] = 100
	if _, reason := s.QuoteResidentDelivery(o.ID); reason != "Chưa đủ món trong túi; hàng trong giỏ không được lấy." {
		t.Fatal("shipping counted as bag", reason)
	}
	for _, n := range o.Needs {
		s.Economy.Bag[n.Item] = n.Quantity + 1
	}
	s.Economy.Bag[ProduceItem(CropWheat)] = (BagSlots - len(o.Needs)) * StackLimit
	if usedSlots(s.Economy.Bag) != BagSlots {
		t.Fatal("fixture not full")
	}
	snapshot := maps.Clone(s.Economy.Bag)
	if q, reason := s.QuoteResidentDelivery(o.ID); q.Ready || reason != "Túi không đủ chỗ nhận thưởng." || s.BeginResidentDelivery(o.ID) != nil {
		t.Fatal("missing capacity error", reason)
	}
	if !maps.Equal(snapshot, s.Economy.Bag) || s.Economy.TransactionSeq != 0 {
		t.Fatal("failed quote altered bag")
	}
	first := o.Needs[0]
	s.Economy.Bag[first.Item] = first.Quantity
	d := s.BeginResidentDelivery(o.ID)
	if d == nil {
		t.Fatal("freed input slot should allow reward")
	}
	ev, err := s.CommitResidentDelivery(d)
	if err != nil || len(ev.Transaction.Outputs) != 1 || s.BagQty(CheeseItem) != 1 || usedSlots(s.Economy.Bag) != BagSlots || s.ShipQty(first.Item) != 100 {
		t.Fatal("actual reward capacity", ev, err)
	}
}
func TestResidentOrderStatePinAndDawn(t *testing.T) {
	s, o := residentStateOffer(t)
	if !s.PinResidentOffer(o.ID, true) {
		t.Fatal("pin")
	}
	pin := s.ResidentOffers()[0]
	prior := s.BeginResidentDelivery(o.ID)
	s.Advance(Day + 360 - s.Minutes - 1)
	if !reflect.DeepEqual(s.ResidentOffers()[0], pin) {
		t.Fatal("rotated before 06:00")
	}
	s.Advance(1)
	if !reflect.DeepEqual(s.ResidentOffers()[0], pin) {
		t.Fatal("lost pinned snapshot")
	}
	if _, err := s.CommitResidentDelivery(prior); err == nil {
		t.Fatal("old-day quote committed")
	}
	fresh := s.BeginResidentDelivery(o.ID)
	if fresh == nil {
		t.Fatal("pinned quote not ready")
	}
	if ev, err := s.CommitResidentDelivery(fresh); err != nil || ev.Transaction.SourceID != o.ID {
		t.Fatal(ev, err)
	}
	if err := s.ValidateEconomy(); err != nil {
		t.Fatal(err)
	}
}
func TestResidentOrderStateRejectCorruptMetAndOffer(t *testing.T) {
	s, o := residentStateOffer(t)
	p := s.Economy.ResidentOrders
	delete(p.Met, o.ResidentID)
	if s.ValidateEconomy() == nil {
		t.Fatal("accepted un-met order")
	}
	p.Met[o.ResidentID] = true
	p.Met["bad/id"] = true
	if s.ValidateEconomy() == nil {
		t.Fatal("accepted corrupt ID")
	}
	delete(p.Met, "bad/id")
	p.Book.Offers[0].RewardCoins++
	if s.ValidateEconomy() == nil {
		t.Fatal("accepted corrupt reward")
	}
}

func TestResidentOrderStateB0SequenceInvalidatesEvenIdenticalBalances(t *testing.T) {
	s, o := residentStateOffer(t)
	d := s.BeginResidentDelivery(o.ID)
	if d == nil {
		t.Fatal("quote")
	}
	item := o.Needs[0].Item
	bag := maps.Clone(s.Economy.Bag)
	ticket, err := s.PreviewEconomyTransaction(EconomyTransaction{
		Inputs: []ItemAmount{{item, 1}}, Outputs: []ItemAmount{{item, 1}}, EventKind: EventTransaction, SourceID: "test-identical-wallet",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitEconomyTransaction(ticket); err != nil || !maps.Equal(bag, s.Economy.Bag) {
		t.Fatal("same-value transaction failed", err)
	}
	if _, err = s.CommitResidentDelivery(d); err == nil || s.Economy.TransactionSeq != 1 || s.ResidentOffers()[0].Fulfilled {
		t.Fatal("stale sequence accepted")
	}
	d = s.BeginResidentDelivery(o.ID)
	if ev, err := s.CommitResidentDelivery(d); err != nil || ev.Sequence != 2 {
		t.Fatal(ev, err)
	}
}

func TestResidentOrderStateIndependentTicketsAndReadOnlyProjection(t *testing.T) {
	s, o := residentStateOffer(t)
	for _, n := range o.Needs {
		s.Economy.Bag[n.Item] = 2 * n.Quantity
	}
	snapshot := func() []byte {
		t.Helper()
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := snapshot()
	for range 20 {
		view := s.ResidentOffers()
		q, _ := s.QuoteResidentDelivery(o.ID)
		if !q.Ready || len(view) != 1 {
			t.Fatal("read projection", q)
		}
		view[0].Needs[0].Quantity = 9999
		q.Offer.Needs[0].Quantity = 9999
		q.Have[0] = 0
	}
	if !bytes.Equal(before, snapshot()) {
		t.Fatal("projection changed canonical state")
	}
	a, b := s.BeginResidentDelivery(o.ID), s.BeginResidentDelivery(o.ID)
	if a == nil || b == nil || a == b {
		t.Fatal("need independent valid tickets")
	}
	coins, seq := s.Coins, s.Economy.TransactionSeq
	if ev, err := s.CommitResidentDelivery(a); err != nil || ev.Sequence != seq+1 {
		t.Fatal(ev, err)
	}
	after := snapshot()
	if _, err := s.CommitResidentDelivery(b); err == nil || !bytes.Equal(after, snapshot()) ||
		s.Coins != coins+o.RewardCoins || s.Economy.TransactionSeq != seq+1 || !s.ResidentOffers()[0].Fulfilled {
		t.Fatal("independent stale ticket granted a second reward")
	}
	for _, n := range o.Needs {
		if s.BagQty(n.Item) != n.Quantity {
			t.Fatal("second bundle consumed", n.Item)
		}
	}
}

func TestResidentOrderStateCoinOverflowLeavesFreshQuotePossible(t *testing.T) {
	s, o := residentStateOffer(t)
	coins := s.Coins
	d := s.BeginResidentDelivery(o.ID)
	if d == nil {
		t.Fatal("initial quote")
	}
	s.Coins = int(^uint(0) >> 1)
	before, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.CommitResidentDelivery(d)
	q, _ := s.QuoteResidentDelivery(o.ID)
	after, merr := json.Marshal(s)
	if err == nil || merr != nil || q.Ready || s.BeginResidentDelivery(o.ID) != nil || !bytes.Equal(before, after) {
		t.Fatal("overflow accepted or mutated state", err, merr)
	}
	s.Coins = coins
	if fresh := s.BeginResidentDelivery(o.ID); fresh == nil {
		t.Fatal("fresh quote unavailable after restoring balance")
	} else {
		fresh.Cancel()
	}
}
