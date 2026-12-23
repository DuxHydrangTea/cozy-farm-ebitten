package river

import (
	c "cozyfarm.local/golang/content/river"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func standAtShop(t *testing.T, s *State, mode TownTradeMode) {
	t.Helper()
	if !s.InTown() {
		s.Player = FarmTownGate().Center()
		if !s.TryTravel() {
			t.Fatal("farm gate did not lead into town")
		}
	}
	for _, f := range c.Active().Town.Fixtures {
		if f.Service == mode.Service() && f.Approach != nil {
			s.Player = At(f.Approach[0], f.Approach[1]).Center()
			if !s.Fits(s.Player) || s.NearbyTownService() != mode.Service() {
				t.Fatal("configured counter not available", f.ID)
			}
			return
		}
	}
	t.Fatal("missing counter", mode)
}
func TestTownCounterCatalogsAreDistinctAndUseExistingPrices(t *testing.T) {
	s := New()
	if a := s.TownTradeItems(TownBuy); len(a) != 0 {
		t.Fatal("remote catalog allowed")
	}
	standAtShop(t, s, TownBuy)
	buy := s.TownTradeItems(TownBuy)
	if len(buy) != int(cropCount)+1 || !slices.Contains(buy, RationItem) {
		t.Fatal(buy)
	}
	for _, k := range Crops() {
		id := SeedItem(k)
		if !slices.Contains(buy, id) || TownUnitPrice(TownBuy, id) != SeedPrice(k) {
			t.Fatal(k)
		}
	}
	if TownUnitPrice(TownBuy, RationItem) != FeedUnitPrice || s.BeginTownTrade(TownBuy, EggItem, 1) != nil || s.BeginTownTrade(TownSell, EggItem, 1) != nil {
		t.Fatal("wrong shop or item accepted")
	}
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): 4, EggItem: 2, MilkItem: 1, FlourItem: 1, CheeseItem: 2, LegacyItem: 1, RationItem: 2, SeedItem(CropApple): 3}
	s.Economy.Shipping = map[FarmItem]int{ProduceItem(CropApple): 4, EggItem: 3}
	standAtShop(t, s, TownSell)
	sale := s.TownTradeItems(TownSell)
	if len(sale) != 6 {
		t.Fatal(sale)
	}
	for _, id := range sale {
		if id.Price() <= 0 || TownUnitPrice(TownSell, id) != id.Price() || s.BagQty(id) <= 0 {
			t.Fatal("not sellable from bag", id)
		}
	}
	for _, id := range []FarmItem{RationItem, SeedItem(CropApple), ProduceItem(CropApple), FarmItem(31), FarmItem(-1)} {
		if s.BeginTownTrade(TownSell, id, 1) != nil {
			t.Fatal("sold a seed, feed, queued-only, or invalid ID", id)
		}
	}
}
func TestTownConfirmedPurchaseAndImmediateSaleLeaveQueuesAlone(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): 4, EggItem: 1}
	s.Economy.Shipping = map[FarmItem]int{ProduceItem(CropWheat): 2}
	s.Coins = 100
	standAtShop(t, s, TownBuy)
	old := s.BeginTownTrade(TownBuy, SeedItem(CropWheat), 2)
	if old == nil {
		t.Fatal("missing buy")
	}
	q := old.Quote()
	if q.Total != 4 || q.WalletBefore != 100 || q.WalletAfter != 96 || q.BagAfter != 2 || s.Coins != 100 || s.BagQty(q.Item) != 0 {
		t.Fatal(q)
	}
	old.Cancel()
	if s.CommitTownTrade(old) {
		t.Fatal("cancelled ticket accepted")
	}
	buy := s.BeginTownTrade(TownBuy, SeedItem(CropWheat), 2)
	clone := *buy
	if !s.CommitTownTrade(buy) || s.CommitTownTrade(&clone) || s.BagQty(q.Item) != 2 || s.Coins != 96 {
		t.Fatal("did not debit exactly once")
	}
	standAtShop(t, s, TownSell)
	sell := s.BeginTownTrade(TownSell, ProduceItem(CropWheat), 3)
	q = sell.Quote()
	if q.Total != 18 || q.WalletAfter != 114 || q.BagBefore != 4 || q.BagAfter != 1 || s.Coins != 96 {
		t.Fatal(q)
	}
	if !s.CommitTownTrade(sell) || s.CommitTownTrade(sell) || s.BagQty(q.Item) != 1 || s.Coins != 114 || s.ShipQty(q.Item) != 2 || s.Economy.LatestReceipt != nil {
		t.Fatal("immediate sale duplicated qty/money or touched queued shipment")
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var re State
	if err = json.Unmarshal(raw, &re); err != nil {
		t.Fatal(err)
	}
	if err = re.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	if re.BagQty(q.Item) != 1 || re.Coins != 114 || re.ShipQty(q.Item) != 2 {
		t.Fatal("reopened town changed balances")
	}
	re.Minutes += Day
	re.settleFarm()
	if re.Coins != 126 || re.ShipQty(q.Item) != 0 || re.BagQty(q.Item) != 1 {
		t.Fatal("dawn must pay only for already queued two wheat", re.Coins)
	}
}
func TestTownQuotesRespectGenuineBagRoomAffordabilityAndOverflow(t *testing.T) {
	s := New()
	standAtShop(t, s, TownBuy)
	s.Economy.Bag = map[FarmItem]int{SeedItem(CropWheat): BagSlots*StackLimit - 1}
	s.Coins = 30
	q := s.QuoteTownTrade(TownBuy, SeedItem(CropWheat), int(^uint(0)>>1))
	if q.Quantity != 1 || q.Total != 2 || !q.Ready() {
		t.Fatal(q)
	}
	if s.BeginTownTrade(TownBuy, SeedItem(CropApple), 1) != nil {
		t.Fatal("full slots accepted different seed")
	}
	if !s.CommitTownTrade(s.BeginTownTrade(TownBuy, SeedItem(CropWheat), 100)) || s.BagQty(SeedItem(CropWheat)) != BagSlots*StackLimit || s.Coins != 28 {
		t.Fatal("partial stack purchase wrong")
	}
	s.Economy.Bag = map[FarmItem]int{}
	s.Coins = 5
	if q = s.QuoteTownTrade(TownBuy, RationItem, 400); q.Quantity != 1 || q.Total != 3 {
		t.Fatal("wallet cap", q)
	}
	for _, qty := range []int{0, -1} {
		if s.BeginTownTrade(TownBuy, RationItem, qty) != nil {
			t.Fatal("nonpositive request")
		}
	}
	standAtShop(t, s, TownSell)
	s.Economy.Bag = map[FarmItem]int{MilkItem: 5}
	const maxInt = int(^uint(0) >> 1)
	s.Coins = maxInt - 10
	q = s.QuoteTownTrade(TownSell, MilkItem, 5)
	if q.Quantity != 1 || q.Total != 8 || !s.CommitTownTrade(s.BeginTownTrade(TownSell, MilkItem, 5)) || s.Coins != maxInt-2 {
		t.Fatal(q, s.Coins)
	}
	if s.BeginTownTrade(TownSell, MilkItem, 1) != nil {
		t.Fatal("wallet overflow accepted")
	}
}
func TestTownChangedCounterOrBagInvalidatesReview(t *testing.T) {
	s := New()
	standAtShop(t, s, TownBuy)
	id := SeedItem(CropWheat)
	n := s.BagQty(id)
	q := s.BeginTownTrade(TownBuy, id, 2)
	standAtShop(t, s, TownSell)
	if s.CommitTownTrade(q) || s.BagQty(id) != n {
		t.Fatal("wrong counter accepted purchase")
	}
	standAtShop(t, s, TownBuy)
	if s.CommitTownTrade(q) {
		t.Fatal("used stale ticket when returning")
	}
	q = s.BeginTownTrade(TownBuy, id, 2)
	s.Coins--
	if s.CommitTownTrade(q) || s.BagQty(id) != n {
		t.Fatal("stale wallet accepted")
	}
	q = s.BeginTownTrade(TownBuy, id, 2)
	s.Player = TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("return")
	}
	if s.CommitTownTrade(q) {
		t.Fatal("review survived return to farm")
	}
	standAtShop(t, s, TownSell)
	s.Economy.Bag[EggItem] = 3
	q = s.BeginTownTrade(TownSell, EggItem, 3)
	s.Economy.Bag[EggItem] = 2
	before := s.Coins
	if s.CommitTownTrade(q) || s.Coins != before || s.BagQty(EggItem) != 2 || !reflect.DeepEqual(s.Economy.Shipping, map[FarmItem]int{}) {
		t.Fatal("stale sale silently shrank or changed ledger")
	}
}
