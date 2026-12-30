package river

import (
	"fmt"
	"math"
)

// FarmItem IDs are persistent: keep the crop and seed ranges stable when adding crops.
type FarmItem int

const (
	seedBase    FarmItem = 0
	produceBase FarmItem = 32
	RationItem  FarmItem = 64 + iota - 2
	EggItem
	MilkItem
	FlourItem
	CheeseItem
	LegacyItem
	StoneItem      // 70: reserved for verified surface resource nodes
	OreItem        // 71: reserved for verified surface resource nodes
	BerryJamItem   // 72
	FruitJuiceItem // 73
	CommonFishItem // 74
	RiverFishItem  // 75
	RareFishItem   // 76
	OmeletteItem   // 77: verified existing Food Icons art
	BreadItem      // 78
	SaladItem      // 79
	CookedFishItem // 80
	FruitTartItem  // 81
	HoneyItem      // 82
	FarmItemCount
)
const BagSlots = 36
const StackLimit = 99
const ledgerLimit = 1000000

func SeedItem(c Crop) FarmItem {
	if !c.Valid() {
		return -1
	}
	return seedBase + FarmItem(c)
}
func ProduceItem(c Crop) FarmItem {
	if !c.Valid() {
		return -1
	}
	return produceBase + FarmItem(c)
}
func (i FarmItem) valid() bool {
	return i >= 0 && (i < FarmItem(cropCount) || i >= produceBase && i < produceBase+FarmItem(cropCount) || i >= RationItem && i < FarmItemCount)
}
func (i FarmItem) Name() string {
	switch {
	case !i.valid():
		return "—"
	case i < produceBase:
		return "Hạt " + Crop(i).Name()
	case i < RationItem:
		return Crop(i - produceBase).Name()
	}
	return [...]string{"Khẩu phần", "Trứng", "Sữa", "Bột mì", "Phô mai", "Sản phẩm cũ", "Đá", "Quặng", "Mứt quả mọng", "Nước ép trái cây", "Cá thường", "Cá sông", "Cá hiếm", "Trứng chiên", "Bánh mì", "Salad", "Cá áp chảo", "Tart trái cây", "Mật ong"}[i-RationItem]
}
func (i FarmItem) Price() int {
	if !i.valid() {
		return 0
	}
	if i >= produceBase && i < RationItem {
		return Crop(i - produceBase).HarvestCoins()
	}
	switch i {
	case EggItem:
		return 5
	case MilkItem:
		return 8
	case FlourItem:
		return 8
	case CheeseItem:
		return 11
	case LegacyItem:
		return 5
	case BerryJamItem:
		return 20
	case FruitJuiceItem:
		return 30
	case CommonFishItem:
		return 6
	case RiverFishItem:
		return 10
	case RareFishItem:
		return 20
	case OmeletteItem:
		return 13
	case BreadItem:
		return 20
	case SaladItem, CookedFishItem:
		return 16
	case FruitTartItem:
		return 28
	case HoneyItem:
		return 4
	}
	return 0
}
func SeedPrice(c Crop) int {
	if !c.Valid() {
		return 0
	}
	return max(2, (c.HarvestCoins()+2)/3)
}

type FarmEconomy struct {
	Version                  int
	Bag                      map[FarmItem]int
	Shipping                 map[FarmItem]int
	LastPaidDay, LastPayment int
	LastForageDay            int
	LatestReceipt            *ShipmentReceipt       `json:"latestReceipt,omitempty"`
	LocalOrders              *LocalOrderProgress    `json:"localOrders,omitempty"`
	TransactionSeq           uint64                 `json:"transactionSeq,omitempty"`
	ResidentOrders           *ResidentOrderProgress `json:"residentOrders,omitempty"`
	Affinity                 *AffinityProgress      `json:"affinity,omitempty"`
	PlayerStall              *PlayerStall           `json:"playerStall,omitempty"`
	Kitchen                  *ProcessingQueue       `json:"kitchen,omitempty"`
	ProduceFair              *ProduceFair           `json:"produceFair,omitempty"`
}

func careDay(m int) int {
	if m < 360 {
		return -1
	}
	return (m - 360) / Day
}

// NextDawnDay returns the zero-based calendar day of the next 06:00
// settlement. UI calendar labels add one, just as shipment receipts do.
func (s *State) NextDawnDay() int { return careDay(s.Minutes) + 1 }

func starterEconomy(m int) *FarmEconomy {
	return &FarmEconomy{Version: 1, Bag: map[FarmItem]int{SeedItem(CropWheat): 12, RationItem: 9}, Shipping: make(map[FarmItem]int), LastPaidDay: careDay(m), LastForageDay: -2}
}

// Only call after decoding a legacy state: old generic goods retained separately at their old sale value.
func (s *State) MigrateFarm() {
	if s.Economy != nil || s.Version != 1 || s.InTown() {
		return
	}
	s.LegacyEconomyLoaded = true
	s.Economy = starterEconomy(s.Minutes)
	for i := range s.Objects {
		o := &s.Objects[i]
		for j := range o.Herd {
			o.LegacyGoods += o.Herd[j].Goods
			o.Herd[j].Goods = 0
		}
	}
}
func (s *State) BagQty(i FarmItem) int {
	if s.Economy == nil || !i.valid() {
		return 0
	}
	return s.Economy.Bag[i]
}
func (s *State) ShipQty(i FarmItem) int {
	if s.Economy == nil || !i.valid() {
		return 0
	}
	return s.Economy.Shipping[i]
}
func slotCount(n int) int {
	if n <= 0 {
		return 0
	}
	return 1 + (n-1)/StackLimit
}
func usedSlots(m map[FarmItem]int) int {
	k := 0
	for _, n := range m {
		k += slotCount(n)
	}
	return k
}

// farmStackRoom counts both matching stack space and wholly empty bag slots.
func farmStackRoom(have, freeSlots int) int {
	room := freeSlots * StackLimit
	if rem := have % StackLimit; rem != 0 {
		room += StackLimit - rem
	}
	return room
}

// ItemSlotCount and ItemStackRoom use the authoritative per-item stack
// limit. Invalid arguments fail closed; no partial or overflowing arithmetic.
func (s *State) ItemSlotCount(i FarmItem, n int) int {
	if n <= 0 {
		return 0
	}
	limit := s.ItemStackLimit(i)
	if !i.valid() || limit <= 0 {
		return BagSlots + 1
	}
	return 1 + (n-1)/limit
}
func (s *State) ItemStackRoom(i FarmItem, have, freeSlots int) int {
	limit := s.ItemStackLimit(i)
	if !i.valid() || limit <= 0 || have < 0 || freeSlots < 0 || freeSlots > math.MaxInt32/limit {
		return 0
	}
	room := freeSlots * limit
	if rem := have % limit; rem != 0 {
		extra := limit - rem
		if room > math.MaxInt32-extra {
			return 0
		}
		room += extra
	}
	return room
}

// UsedItemSlots is shared by bag and warehouse previews. It handles a
// malformed map conservatively without an overflowing sum.
func (s *State) UsedItemSlots(items map[FarmItem]int) int {
	slots := 0
	for i, n := range items {
		if !i.valid() || n < 0 {
			return math.MaxInt32
		}
		count := s.ItemSlotCount(i, n)
		if count > math.MaxInt32-slots {
			return math.MaxInt32
		}
		slots += count
	}
	return slots
}
func (s *State) UsedBagSlots() int {
	if s == nil || s.Economy == nil || s.Economy.Bag == nil {
		return 0
	}
	return s.UsedItemSlots(s.Economy.Bag)
}
func (s *State) ItemRoom(i FarmItem) int {
	if s == nil || s.Economy == nil || s.Economy.Bag == nil || !i.valid() {
		return 0
	}
	used := s.UsedBagSlots()
	if used > BagSlots {
		return 0
	}
	return s.ItemStackRoom(i, s.BagQty(i), BagSlots-used)
}
func (s *State) itemBagLimit(i FarmItem) int {
	limit := s.ItemStackLimit(i)
	if !i.valid() || limit <= 0 || limit > math.MaxInt32/BagSlots {
		return 0
	}
	return limit * BagSlots
}
func (s *State) ItemLedgerLimit(i FarmItem) int {
	if !i.valid() {
		return 0
	}
	yield := s.ItemYield(i)
	if yield <= 0 || yield > math.MaxInt32/ledgerLimit {
		return 0
	}
	return ledgerLimit * yield
}
func (s *State) CoinBalanceLimit() int {
	if s.UnitEconomyActive() {
		return math.MaxInt32
	}
	return int(^uint(0) >> 1)
}
func (s *State) balanceCoinsAfter(before, delta int) (int, bool) {
	limit := s.CoinBalanceLimit()
	if before < 0 || before > limit || delta < -before || delta > limit-before {
		return 0, false
	}
	return before + delta, true
}

func (s *State) CanCarry(i FarmItem, n int) bool {
	return n > 0 && n <= s.ItemRoom(i)
}

// Trade items atomically. Releasing the last stack may free a needed output slot.
func (s *State) exchange(in FarmItem, take int, out FarmItem, give int) bool {
	if s.Economy == nil || s.Economy.Bag == nil || take < 0 || give < 0 || give > s.itemBagLimit(out) || take > 0 && !in.valid() || give > 0 && !out.valid() {
		return false
	}
	b := s.Economy.Bag
	if take > 0 {
		if b[in] < take {
			return false
		}
		b[in] -= take
	}
	if give > 0 && !s.CanCarry(out, give) {
		if take > 0 {
			b[in] += take
		}
		return false
	}
	if take > 0 && b[in] == 0 {
		delete(b, in)
	}
	if give > 0 {
		b[out] += give
	}
	return true
}
func (s *State) BuySeeds(c Crop, n int) bool {
	if !s.buy(SeedItem(c), s.SeedUnitPrice(c), n) {
		return false
	}
	s.PinNewSeed(c)
	return true
}

const FeedUnitPrice = 3

func (s *State) BuyFeed(n int) bool { return s.buy(RationItem, s.CoinScale(FeedUnitPrice), n) }
func (s *State) buy(i FarmItem, price, n int) bool {
	if price <= 0 || n <= 0 || n > s.itemBagLimit(i) || s.Coins < 0 || s.Coins > s.CoinBalanceLimit() || s.Coins/price < n || !s.exchange(0, 0, i, n) {
		return false
	}
	s.Coins -= price * n
	return true
}

const DailyFodder = 3

type FodderCutStatus uint8

const (
	FodderUnavailable FodderCutStatus = iota
	FodderReady
	FodderAlreadyCut
	FodderNeedsBagRoom
)

// CutFodderStatus is the same eligibility for preview and actual harvest.
func (s *State) CutFodderStatus() FodderCutStatus {
	if s.Economy == nil || s.Economy.Bag == nil {
		return FodderUnavailable
	}
	if s.Economy.LastForageDay == careDay(s.Minutes) {
		return FodderAlreadyCut
	}
	if !s.CanCarry(RationItem, DailyFodder) {
		return FodderNeedsBagRoom
	}
	return FodderReady
}

func (s *State) CutFodder() bool {
	if s.CutFodderStatus() != FodderReady || !s.exchange(0, 0, RationItem, DailyFodder) {
		return false
	}
	s.Economy.LastForageDay = careDay(s.Minutes)
	return true
}
func (s *State) ProcessFarm(recipe int) bool {
	return s.ProcessFarmBatch(recipe, 1)
}

// MaxShip is the quantity the player can currently move from this bag item to
// the existing dawn ledger. Ship still validates and commits an exact quantity.
func (s *State) MaxShip(i FarmItem) int {
	if s.InTown() || s.ItemPrice(i) <= 0 || s.Economy == nil || s.Economy.Shipping == nil {
		return 0
	}
	qty := s.ShipQty(i)
	if qty < 0 || qty > s.ItemLedgerLimit(i) {
		return 0
	}
	pending, ok := s.shipmentValueChecked()
	if !ok {
		return 0
	}
	valueRoom := (s.CoinBalanceLimit() - pending) / s.ItemPrice(i)
	return max(0, min(s.BagQty(i), s.ItemLedgerLimit(i)-qty, valueRoom))
}
func (s *State) Ship(i FarmItem, n int) bool {
	if n <= 0 || n > s.MaxShip(i) || !s.exchange(i, n, 0, 0) {
		return false
	}
	s.Economy.Shipping[i] += n
	return true
}

// MaxWithdrawShip returns exactly what can return to the bag now. It is a
// preview only; WithdrawShip still verifies the exact transaction at use.
func (s *State) MaxWithdrawShip(i FarmItem) int {
	if s.InTown() || s.ItemPrice(i) <= 0 || s.Economy == nil || s.Economy.Bag == nil {
		return 0
	}
	return max(0, min(s.ShipQty(i), s.ItemRoom(i)))
}

func (s *State) WithdrawShip(i FarmItem, n int) bool {
	if n <= 0 || n > s.MaxWithdrawShip(i) || !s.exchange(0, 0, i, n) {
		return false
	}
	s.Economy.Shipping[i] -= n
	if s.Economy.Shipping[i] == 0 {
		delete(s.Economy.Shipping, i)
	}
	return true
}

// All line products and the running sum are checked before any payment.
// The return value intentionally distinguishes invalid/over-limit from empty.
func (s *State) shipmentValueChecked() (int, bool) {
	if s.Economy == nil {
		return 0, true
	}
	sum, limit := 0, s.CoinBalanceLimit()
	for i, n := range s.Economy.Shipping {
		if !i.valid() || s.ItemPrice(i) <= 0 || n < 0 || n > s.ItemLedgerLimit(i) {
			return 0, false
		}
		if n == 0 {
			continue
		}
		value, err := s.ItemValueChecked(i, n)
		if err != nil || value < 0 || value > limit-sum {
			return 0, false
		}
		sum += value
	}
	return sum, true
}
func (s *State) ShipmentValue() int {
	sum, _ := s.shipmentValueChecked()
	return sum
}
func (s *State) pen(i int) *Object {
	if s.InTown() || s.InInterior() || i < 0 || i >= len(s.Objects) || !s.Objects[i].Kind.Pen() {
		return nil
	}
	return &s.Objects[i]
}

// PenFeedPlan quotes only transfers from the owned ration bag. ForDawn
// covers animals that can produce but still miss feed in the next real plan.
type PenFeedPlan struct {
	Trough, Capacity, Bag, ForDawn, ToMax int
}

func (s *State) PlanPenFeed(i int) PenFeedPlan {
	o := s.pen(i)
	if o == nil {
		return PenFeedPlan{}
	}
	p := PenFeedPlan{Trough: o.Feed, Capacity: 3 * len(o.Herd), Bag: s.BagQty(RationItem)}
	p.ToMax = max(0, min(p.Capacity-p.Trough, p.Bag))
	p.ForDawn = min(p.ToMax, s.NextPenDawn(i).NeedsFeed)
	return p
}

func (s *State) FeedPen(i int) int {
	return s.feedPen(i, s.PlanPenFeed(i).ToMax)
}

func (s *State) FeedPenForDawn(i int) int {
	return s.feedPen(i, s.PlanPenFeed(i).ForDawn)
}

func (s *State) feedPen(i, n int) int {
	o := s.pen(i)
	if o == nil || n <= 0 || len(o.Herd) > MaxPenHerd || n > 3*len(o.Herd)-o.Feed || !s.exchange(RationItem, n, 0, 0) {
		return 0
	}
	o.Feed += n
	s.markObjectDirty(i)
	return n
}
func (s *State) BuyAnimal(i int) bool {
	if s.pen(i) == nil {
		return false
	}
	ref, ok := s.PenRefAt(i)
	if !ok {
		return false
	}
	ticket, err := s.BeginPenAction(ref, PenBuyAnimal)
	if err != nil {
		return false
	}
	_, err = s.CommitPenAction(ticket)
	return err == nil
}
func (s *State) CollectPen(i int) bool { return s.CollectPenYield(i).Taken() > 0 }
func (s *State) settleFarm() {
	if s.Economy == nil {
		return
	}
	day := careDay(s.Minutes)
	if day <= s.Economy.LastPaidDay {
		return
	}
	s.Economy.LastPayment = 0
	// A full wallet cannot destroy paid-but-unread goods. Keep the entire
	// ledger queued (withdrawable), attempt it again at the next dawn, and
	// still advance the other daily care exactly once.
	if payout, valid := s.shipmentValueChecked(); valid {
		if coins, ok := s.balanceCoinsAfter(s.Coins, payout); ok {
			s.Economy.LastPayment = payout
			if payout > 0 {
				s.Economy.LatestReceipt = s.makeShipmentReceipt(day, payout, s.Economy.Shipping)
			}
			s.Coins = coins
			clear(s.Economy.Shipping)
		}
	}
	s.Economy.LastPaidDay = day
	// Optional orders rotate on the same care-day boundary; no rewards here.
	_ = s.RefreshResidentOrders()
	if s.RealtimeRules == nil {
		s.deliverSiloDawn(day)
		for i := range s.Objects {
			if o := &s.Objects[i]; o.Kind.Pen() {
				o.settlePenDawn(day)
				s.markObjectDirty(i)
			}
		}
	}
}
func (s *State) ValidateEconomy() error {
	bad := fmt.Errorf("dữ liệu hàng hóa hoặc máng ăn không hợp lệ")
	e := s.Economy
	if e == nil || e.Version != 1 || e.Bag == nil || e.Shipping == nil || e.LastPaidDay > careDay(s.Minutes) || e.LastPaidDay < -1 || e.LastForageDay > careDay(s.Minutes) || e.LastForageDay < -2 || e.LastPayment < 0 || e.LastPayment > s.CoinBalanceLimit() || !s.validShipmentReceipt(e.LatestReceipt, e.LastPaidDay) || !e.LocalOrders.valid(careDay(s.Minutes)) {
		return bad
	}
	if s.UnitEconomyActive() && (s.Coins < 0 || s.Coins > s.CoinBalanceLimit()) {
		return bad
	}
	if err := s.validatePenDurable(); err != nil {
		return err
	}
	if err := e.ResidentOrders.validate(careDay(s.Minutes), s); err != nil {
		return fmt.Errorf("dữ liệu đơn cư dân không hợp lệ: %w", err)
	}
	if err := e.Affinity.validate(s); err != nil {
		return fmt.Errorf("dữ liệu thiện cảm không hợp lệ: %w", err)
	}
	if e.PlayerStall != nil && (!e.PlayerStall.Valid() || e.PlayerStall.UnitEconomy != s.UnitEconomyActive() || e.PlayerStall.LastSimulatedMinute != s.Minutes) {
		return fmt.Errorf("dữ liệu quầy hàng không hợp lệ")
	}
	if e.ProduceFair != nil && (!e.ProduceFair.Valid() || e.ProduceFair.LastMinute != s.Minutes) {
		return fmt.Errorf("dữ liệu hội chợ không hợp lệ")
	}
	if e.Kitchen != nil && !validKitchenQueue(e.Kitchen, s) {
		return fmt.Errorf("dữ liệu bếp không hợp lệ")
	}
	for i, n := range e.Bag {
		if !i.valid() || n < 0 || n > s.itemBagLimit(i) {
			return bad
		}
	}
	if s.UsedBagSlots() > BagSlots {
		return bad
	}
	for i, n := range e.Shipping {
		if s.ItemPrice(i) <= 0 || n < 0 || n > s.ItemLedgerLimit(i) {
			return bad
		}
	}
	if _, ok := s.shipmentValueChecked(); !ok {
		return bad
	}
	for _, o := range s.Objects {
		if o.Feed < 0 || o.Feed > 3*MaxPenHerd || o.LegacyGoods < 0 || o.LegacyGoods > ledgerLimit || !o.Kind.Pen() && (o.Feed > 0 || o.LegacyGoods > 0) {
			return bad
		}
		product := EggItem
		if o.Kind == Barn {
			product = MilkItem
		}
		for _, a := range o.Herd {
			if a.Goods < 0 || a.Goods > 3*s.ItemYield(product) {
				return bad
			}
		}
	}
	return nil
}

func (c Crop) WetDays() float64 { return c.rule().days }
