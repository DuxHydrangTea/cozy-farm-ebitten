package river

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"testing"

	rivercontent "cozyfarm.local/golang/content/river"
)

func residentEligibility() ResidentOrderEligibility {
	exists := func(id string) bool {
		for _, r := range rivercontent.Active().Town.Residents {
			if r.ID == id {
				return true
			}
		}
		return false
	}
	return ResidentOrderEligibility{ResidentExists: exists, ResidentMet: exists, ItemUnlocked: func(i FarmItem) bool { return i.valid() }, UnlockMet: func(string) bool { return true }}
}
func residentTestCatalog() []ResidentOrderTemplate {
	return []ResidentOrderTemplate{
		{ID: "a", ResidentID: "thao", Requirements: []LocalOrderLine{{EggItem, 2}, {MilkItem, 1}}, Weight: 1, PremiumPercent: 120, BonusCoins: 2},
		{ID: "b", ResidentID: "tu", Requirements: []LocalOrderLine{{ProduceItem(CropWheat), 3}}, Weight: 4, PremiumPercent: 115, BonusCoins: 1},
		{ID: "c", ResidentID: "hoa", Requirements: []LocalOrderLine{{ProduceItem(CropStrawberry), 2}}, Weight: 2, PremiumPercent: 125, BonusCoins: 1},
		{ID: "d", ResidentID: "thao", Requirements: []LocalOrderLine{{FlourItem, 2}}, Weight: 3, PremiumPercent: 120, BonusCoins: 1},
	}
}
func orderBook(t *testing.T, day int, catalog []ResidentOrderTemplate) *ResidentOrderBook {
	t.Helper()
	b := new(ResidentOrderBook)
	if err := b.Advance(day, 13, catalog, residentEligibility(), FarmItem.Price); err != nil {
		t.Fatal(err)
	}
	return b
}
func marshalOrderBook(t *testing.T, b *ResidentOrderBook) []byte {
	t.Helper()
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// This is an isolated test adapter, not the production B0 transaction. It
// illustrates atomic capacity/coin accounting and exposes failed commits.
type testResidentWallet struct {
	bag, shipping map[FarmItem]int
	coins, cap    int
	fail          bool
	commits       int
}

func (w *testResidentWallet) BagQty(i FarmItem) int { return w.bag[i] }
func (w *testResidentWallet) preview(tx ResidentOrderTransaction) (map[FarmItem]int, bool) {
	if tx.Coins <= 0 || w.coins < 0 || w.coins > w.cap || tx.Coins > w.cap-w.coins {
		return nil, false
	}
	bag := maps.Clone(w.bag)
	for _, line := range tx.Inputs {
		if line.Quantity <= 0 || bag[line.Item] < line.Quantity {
			return nil, false
		}
		bag[line.Item] -= line.Quantity
		if bag[line.Item] == 0 {
			delete(bag, line.Item)
		}
	}
	if out := tx.RewardItem; out != nil {
		bag[out.Item] += out.Quantity
	}
	return bag, usedSlots(bag) <= BagSlots
}
func (w *testResidentWallet) PreviewResidentOrder(tx ResidentOrderTransaction) bool {
	_, ok := w.preview(tx)
	return ok
}
func (w *testResidentWallet) CommitResidentOrder(tx ResidentOrderTransaction) bool {
	bag, ok := w.preview(tx)
	if !ok || w.fail {
		return false
	}
	w.bag = bag
	w.coins += tx.Coins
	w.commits++
	return true
}
func walletFor(o ResidentOrderOffer) *testResidentWallet {
	w := &testResidentWallet{bag: map[FarmItem]int{}, shipping: map[FarmItem]int{}, coins: 100, cap: 1000000}
	for _, n := range o.Needs {
		w.bag[n.Item] = n.Quantity
	}
	return w
}

func TestResidentOrdersDefaultCatalogAndDeterministicRotation(t *testing.T) {
	catalog := DefaultResidentOrderTemplates()
	for day := -1; day < 100; day++ {
		a := orderBook(t, day, catalog)
		if len(a.Offers) != ResidentOrderSlots {
			t.Fatalf("day %d count %d", day, len(a.Offers))
		}
		reversed := slices.Clone(catalog)
		slices.Reverse(reversed)
		b := orderBook(t, day, reversed)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("catalog order affects rotation: day %d", day)
		}
		if a.Offers[0].ResidentID == a.Offers[1].ResidentID || a.Offers[0].ID == a.Offers[1].ID {
			t.Fatal("duplicate offer")
		}
		for _, o := range a.Offers {
			if o.CycleDay != day || o.Fulfilled || o.Pinned || o.RewardCoins < 1 {
				t.Fatalf("bad offer %+v", o)
			}
		}
	}
	// Catalog copies and view copies cannot mutate other snapshots.
	catalog[0].Requirements[0].Quantity = 999
	if DefaultResidentOrderTemplates()[0].Requirements[0].Quantity == 999 {
		t.Fatal("shared catalog data")
	}
	b := orderBook(t, 1, residentTestCatalog())
	v := b.View()
	v[0].Needs[0].Quantity = 999
	if b.Offers[0].Needs[0].Quantity == 999 {
		t.Fatal("view aliases state")
	}
}

func TestResidentOrdersEligibilityAndNoDailyReroll(t *testing.T) {
	e := residentEligibility()
	e.ResidentMet = func(id string) bool { return id == "thao" }
	e.ItemUnlocked = func(i FarmItem) bool { return i != FlourItem }
	c := residentTestCatalog()
	c[0].UnlockKey = "chef"
	e.UnlockMet = func(string) bool { return false }
	var b ResidentOrderBook
	if err := b.Advance(1, 42, c, e, FarmItem.Price); err != nil {
		t.Fatal(err)
	}
	if len(b.Offers) != 0 {
		t.Fatal("locked offer generated")
	}
	e.UnlockMet = func(string) bool { return true }
	if err := b.Advance(1, 42, c, e, FarmItem.Price); err != nil {
		t.Fatal(err)
	}
	if len(b.Offers) != 0 {
		t.Fatal("same day rerolled")
	}
	if err := b.Advance(2, 42, c, e, FarmItem.Price); err != nil {
		t.Fatal(err)
	}
	if len(b.Offers) != 1 || b.Offers[0].TemplateID != "a" {
		t.Fatalf("wrong eligible catalog: %+v", b)
	}
	before := marshalOrderBook(t, &b)
	if err := b.Advance(1, 42, c, e, FarmItem.Price); err == nil {
		t.Fatal("backwards day accepted")
	}
	if !slices.Equal(before, marshalOrderBook(t, &b)) {
		t.Fatal("failed advance mutated book")
	}
}

func TestResidentOrdersPinDawnAndSnapshotPrice(t *testing.T) {
	c := residentTestCatalog()
	b := orderBook(t, careDay(359), c)
	o := b.View()[0]
	if !b.Pin(o.ID, true) {
		t.Fatal("pin rejected")
	}
	pinned := b.View()[0]
	before := marshalOrderBook(t, b)
	pricier := func(i FarmItem) int { return i.Price() * 2 }
	if err := b.Advance(careDay(359), 55, c, residentEligibility(), pricier); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(before, marshalOrderBook(t, b)) {
		t.Fatal("same day advanced")
	}
	if err := b.Advance(careDay(360), 55, c, residentEligibility(), pricier); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pinned, b.Offers[0]) || len(b.Offers) != 2 {
		t.Fatal("pinned terms changed at dawn")
	}
	if b.Offers[1].CycleDay != 0 {
		t.Fatal("daily offer wasn't refreshed")
	}
	// Jump forward multiple days; pinned offer remains and no backlog accumulates.
	if err := b.Advance(90, 55, c, residentEligibility(), pricier); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pinned, b.Offers[0]) || len(b.Offers) != 2 {
		t.Fatal("pinned offer lost after day jump")
	}
	if !b.Pin(o.ID, false) || b.find(o.ID) >= 0 {
		t.Fatal("unpin carried offer should expire")
	}
	if err := b.Advance(90, 55, c, residentEligibility(), pricier); err != nil {
		t.Fatal(err)
	}
	if len(b.Offers) != 1 {
		t.Fatal("unpin caused reroll")
	}
}

func TestResidentOrdersAtomicFulfillAndStaleQuote(t *testing.T) {
	b := orderBook(t, 2, residentTestCatalog()[:1])
	o := b.Offers[0]
	w := walletFor(o)
	w.shipping[EggItem] = 100
	q, ok := b.Quote(o.ID, 2, true, w)
	if !ok || !q.Ready || q.Offer.RewardCoins != 24 {
		t.Fatalf("bad quote %+v", q)
	}
	// 2*5+8=18, 120%=21.6 rounds to 22, plus 2=24.
	initial := marshalOrderBook(t, b)
	initialBag := maps.Clone(w.bag)
	w.fail = true
	if _, ok := b.Fulfill(q, 2, true, w); ok {
		t.Fatal("failed transaction fulfilled")
	}
	if w.coins != 100 || w.commits != 0 || !maps.Equal(w.bag, initialBag) || !slices.Equal(initial, marshalOrderBook(t, b)) {
		t.Fatal("failed commit changed state")
	}
	w.fail = false
	edited := q
	edited.Offer.RewardCoins++
	if _, ok := b.Fulfill(edited, 2, true, w); ok {
		t.Fatal("edited quote accepted")
	}
	edited = q
	edited.Offer.Needs = slices.Clone(q.Offer.Needs)
	edited.Offer.Needs[0].Quantity--
	if _, ok := b.Fulfill(edited, 2, true, w); ok {
		t.Fatal("edited requirements accepted")
	}
	if _, ok := b.Fulfill(q, 2, false, w); ok {
		t.Fatal("interact away accepted")
	}
	w.bag[EggItem]++
	if _, ok := b.Fulfill(q, 2, true, w); ok {
		t.Fatal("stale bag count accepted")
	}
	q, ok = b.Quote(o.ID, 2, true, w)
	if !ok || !q.Ready {
		t.Fatal("refresh not ready")
	}
	event, ok := b.Fulfill(q, 2, true, w)
	if !ok || event.OfferID != o.ID || event.ResidentID != o.ResidentID || event.Day != 2 || event.Coins != 24 {
		t.Fatalf("bad event %+v", event)
	}
	if w.coins != 124 || w.bag[EggItem] != 1 || w.bag[MilkItem] != 0 || w.shipping[EggItem] != 100 || w.commits != 1 || !b.Offers[0].Fulfilled {
		t.Fatal("incorrect commit")
	}
	if _, ok := b.Fulfill(q, 2, true, w); ok || w.commits != 1 {
		t.Fatal("double click duplicated reward")
	}
	if shown, ok := b.Quote(o.ID, 2, true, w); !ok || shown.Ready || !shown.Offer.Fulfilled {
		t.Fatal("completed offer not displayed")
	}
	// A synthetic JSON round trip must preserve no-duplicate status.
	var reload ResidentOrderBook
	if err := json.Unmarshal(marshalOrderBook(t, b), &reload); err != nil {
		t.Fatal(err)
	}
	if err := reload.Validate(2); err != nil {
		t.Fatal(err)
	}
	if _, ok := reload.Fulfill(q, 2, true, w); ok || w.commits != 1 {
		t.Fatal("reload duplicated order")
	}
	if err := reload.Advance(3, 13, residentTestCatalog()[:1], residentEligibility(), FarmItem.Price); err != nil {
		t.Fatal(err)
	}
	if reload.find(o.ID) >= 0 || reload.Offers[0].ID == o.ID {
		t.Fatal("same ID reused")
	}
	if _, ok := reload.Fulfill(q, 3, true, w); ok {
		t.Fatal("previous day quote accepted")
	}
}

func TestResidentOrdersBagOnlyCoinCapAndOptionalReward(t *testing.T) {
	c := residentTestCatalog()[:1]
	c[0].RewardItem = &LocalOrderLine{CheeseItem, 1}
	b := orderBook(t, 0, c)
	o := b.Offers[0]
	w := walletFor(o)
	w.shipping[EggItem] = 100
	delete(w.bag, EggItem)
	q, ok := b.Quote(o.ID, 0, true, w)
	if !ok || q.Ready || q.Have[0] != 0 {
		t.Fatal("shipping counted in bag")
	}
	w.bag[EggItem] = 3
	w.bag[MilkItem] = 2
	w.coins = w.cap - 1
	q, ok = b.Quote(o.ID, 0, true, w)
	if !ok || q.Ready {
		t.Fatal("coin cap was ignored")
	}
	w.coins = 0
	// Fill 34 other slots with wheat, plus two partial ingredient slots.
	w.bag[ProduceItem(CropWheat)] = 34 * StackLimit
	q, ok = b.Quote(o.ID, 0, true, w)
	if !ok || q.Ready {
		t.Fatal("full bag permits reward")
	}
	// Consuming all eggs frees a slot for cheese in the same transaction.
	w.bag[EggItem] = 2
	q, ok = b.Quote(o.ID, 0, true, w)
	if !ok || !q.Ready {
		t.Fatal("input release should create output space")
	}
	if _, ok := b.Fulfill(q, 0, true, w); !ok {
		t.Fatal("atomic reward rejected")
	}
	if usedSlots(w.bag) != BagSlots || w.bag[CheeseItem] != 1 || w.bag[EggItem] != 0 || w.bag[MilkItem] != 1 {
		t.Fatal("capacity accounting wrong")
	}
}

func TestResidentOrdersInvalidCatalogAndSnapshots(t *testing.T) {
	for _, tt := range []struct {
		name  string
		alter func([]ResidentOrderTemplate) []ResidentOrderTemplate
	}{
		{"duplicate", func(c []ResidentOrderTemplate) []ResidentOrderTemplate { return append(c, c[0]) }},
		{"unknown npc", func(c []ResidentOrderTemplate) []ResidentOrderTemplate { c[0].ResidentID = "invented"; return c }},
		{"zero quantity", func(c []ResidentOrderTemplate) []ResidentOrderTemplate { c[0].Requirements[0].Quantity = 0; return c }},
		{"overcapacity", func(c []ResidentOrderTemplate) []ResidentOrderTemplate {
			c[0].Requirements[0].Quantity = BagSlots * StackLimit
			return c
		}},
		{"duplicate inputs", func(c []ResidentOrderTemplate) []ResidentOrderTemplate {
			c[0].Requirements = append(c[0].Requirements, c[0].Requirements[0])
			return c
		}},
		{"invalid item", func(c []ResidentOrderTemplate) []ResidentOrderTemplate { c[0].Requirements[0].Item = -1; return c }},
		{"non-sellable", func(c []ResidentOrderTemplate) []ResidentOrderTemplate {
			c[0].Requirements[0].Item = SeedItem(CropWheat)
			return c
		}},
		{"negative bonus", func(c []ResidentOrderTemplate) []ResidentOrderTemplate { c[0].BonusCoins = -1; return c }},
		{"premium outside range", func(c []ResidentOrderTemplate) []ResidentOrderTemplate { c[0].PremiumPercent = 126; return c }},
		{"bad weight", func(c []ResidentOrderTemplate) []ResidentOrderTemplate { c[0].Weight = 0; return c }},
		{"bad reward", func(c []ResidentOrderTemplate) []ResidentOrderTemplate {
			c[0].RewardItem = &LocalOrderLine{MilkItem, 0}
			return c
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := orderBook(t, 1, residentTestCatalog())
			before := marshalOrderBook(t, b)
			if err := b.Advance(2, 13, tt.alter(residentTestCatalog()), residentEligibility(), FarmItem.Price); err == nil {
				t.Fatal("bad catalog accepted")
			}
			if !slices.Equal(before, marshalOrderBook(t, b)) {
				t.Fatal("invalid catalog partially changed progress")
			}
		})
	}
	for _, tt := range []struct {
		name  string
		alter func(*ResidentOrderBook)
	}{
		{"future day", func(b *ResidentOrderBook) { b.Day++ }},
		{"bad reward", func(b *ResidentOrderBook) { b.Offers[0].RewardCoins++ }},
		{"bad cycle", func(b *ResidentOrderBook) { b.Offers[0].CycleDay++ }},
		{"bad id", func(b *ResidentOrderBook) { b.Offers[0].ID = "other" }},
		{"duplicate offer", func(b *ResidentOrderBook) { b.Offers[1] = b.Offers[0] }},
		{"pin and fulfilled", func(b *ResidentOrderBook) { b.Offers[0].Pinned = true; b.Offers[0].Fulfilled = true }},
		{"wrong day without pin", func(b *ResidentOrderBook) {
			o := &b.Offers[0]
			o.CycleDay--
			o.ID = residentOrderID(o.TemplateID, o.CycleDay)
		}},
		{"excess offers", func(b *ResidentOrderBook) { b.Offers = append(b.Offers, b.Offers[0]) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := orderBook(t, 1, residentTestCatalog())
			tt.alter(b)
			if b.Validate(1) == nil {
				t.Fatal("corrupt snapshot accepted")
			}
		})
	}
	// Missing fields in a synthetic legacy save resolve to zero progress, not reward.
	var old ResidentOrderBook
	if err := json.Unmarshal([]byte("{}"), &old); err != nil {
		t.Fatal(err)
	}
	if old.Validate(1) != nil || old.Initialized || len(old.Offers) != 0 {
		t.Fatal("legacy default invalid")
	}
}

func TestResidentOrdersPinnedFulfillAfterCatalogChange(t *testing.T) {
	c := residentTestCatalog()[:1]
	b := orderBook(t, 0, c)
	o := b.View()[0]
	if !b.Pin(o.ID, true) {
		t.Fatal("pin failed")
	}
	w := walletFor(o)
	prior, ok := b.Quote(o.ID, 0, true, w)
	if !ok || !prior.Ready {
		t.Fatal("original quote failed")
	}
	// The offer was pinned before an update retired its template.
	if err := b.Advance(42, 13, nil, residentEligibility(), FarmItem.Price); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Fulfill(prior, 42, true, w); ok {
		t.Fatal("prior-day quote accepted")
	}
	fresh, ok := b.Quote(o.ID, 42, true, w)
	if !ok || !fresh.Ready || fresh.Offer.RewardCoins != o.RewardCoins {
		t.Fatal("pinned terms lost")
	}
	if event, ok := b.Fulfill(fresh, 42, true, w); !ok || event.Day != 42 || event.Coins != o.RewardCoins {
		t.Fatal("older pinned order not delivered")
	}
	var saved ResidentOrderBook
	if err := json.Unmarshal(marshalOrderBook(t, b), &saved); err != nil {
		t.Fatal(err)
	}
	if err := saved.Validate(42); err != nil {
		t.Fatal(err)
	}
	if _, ok := saved.Fulfill(fresh, 42, true, w); ok {
		t.Fatal("delivery duplicated on reload")
	}
	if err := saved.Advance(43, 13, nil, residentEligibility(), FarmItem.Price); err != nil {
		t.Fatal(err)
	}
	if len(saved.Offers) != 0 {
		t.Fatal("old completion retained after dawn")
	}
}
