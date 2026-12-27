package river

import (
	"errors"
	"maps"
	"sort"
)

// ItemCategory and ItemInfo expose one read-only catalog for River systems.
// IconKey is a logical registry key, not a sprite rectangle. An asset must be
// audited locally before a feature exposes a new item to the player.
type ItemCategory string

const (
	CategorySeed      ItemCategory = "seed"
	CategoryProduce   ItemCategory = "produce"
	CategoryAnimal    ItemCategory = "animal"
	CategoryProcessed ItemCategory = "processed"
	CategoryFeed      ItemCategory = "feed"
	CategoryLegacy    ItemCategory = "legacy"
	CategoryMaterial  ItemCategory = "material"
	CategoryFish      ItemCategory = "fish"
)

type ItemInfo struct {
	ID             FarmItem
	Name, IconKey  string
	BasePrice      int
	Category       ItemCategory
	Sellable       bool
	Orchard, Berry bool
}

func (i FarmItem) Valid() bool { return i.valid() }
func FarmItemInfo(i FarmItem) (ItemInfo, bool) {
	if !i.valid() {
		return ItemInfo{}, false
	}
	v := ItemInfo{ID: i, Name: i.Name(), BasePrice: i.Price(), Sellable: i.Price() > 0}
	switch {
	case i < produceBase:
		v.Category, v.IconKey = CategorySeed, "crop.seed"
	case i < RationItem:
		c := Crop(i - produceBase)
		v.Category, v.IconKey = CategoryProduce, "crop.produce"
		v.Orchard = c.Orchard()
		v.Berry = c == CropPurpleBerry || c == CropRedBerry || c == CropStrawberry
	default:
		switch i {
		case RationItem:
			v.Category, v.IconKey = CategoryFeed, "feed.ration"
		case EggItem:
			v.Category, v.IconKey = CategoryAnimal, "animal.egg"
		case MilkItem:
			v.Category, v.IconKey = CategoryAnimal, "animal.milk"
		case HoneyItem:
			v.Category, v.IconKey = CategoryAnimal, "animal.honey"
		case FlourItem:
			v.Category, v.IconKey = CategoryProcessed, "processed.flour"
		case CheeseItem:
			v.Category, v.IconKey = CategoryProcessed, "processed.cheese"
		case LegacyItem:
			v.Category, v.IconKey = CategoryLegacy, "legacy.goods"
		case StoneItem:
			v.Category, v.IconKey = CategoryMaterial, "material.stone"
		case OreItem:
			v.Category, v.IconKey = CategoryMaterial, "material.ore"
		case BerryJamItem:
			v.Category, v.IconKey = CategoryProcessed, "processed.berry_jam"
		case FruitJuiceItem:
			v.Category, v.IconKey = CategoryProcessed, "processed.fruit_juice"
		case CommonFishItem:
			v.Category, v.IconKey = CategoryFish, "fish.common"
		case RiverFishItem:
			v.Category, v.IconKey = CategoryFish, "fish.river"
		case RareFishItem:
			v.Category, v.IconKey = CategoryFish, "fish.rare"
		case OmeletteItem:
			v.Category, v.IconKey = CategoryProcessed, "processed.omelette"
		case BreadItem:
			v.Category, v.IconKey = CategoryProcessed, "original_food.bread_loaf"
		case SaladItem:
			v.Category, v.IconKey = CategoryProcessed, "original_food.salad_bowl"
		case CookedFishItem:
			v.Category, v.IconKey = CategoryProcessed, "original_food.cooked_fish_dish"
		case FruitTartItem:
			v.Category, v.IconKey = CategoryProcessed, "original_food.fruit_tart"
		default:
			return ItemInfo{}, false
		}
	}
	return v, true
}

// GameClock deliberately uses the existing absolute River minutes and dawn
// boundary; callers persist their own last processed day/tick.
type GameClock struct{ Minute, DawnDay int }

func (s *State) EconomyClock() GameClock {
	return GameClock{Minute: s.Minutes, DawnDay: careDay(s.Minutes)}
}

type ItemAmount struct {
	Item     FarmItem
	Quantity int
}
type EconomyEventKind string

const (
	EventItemObtained   EconomyEventKind = "item_obtained"
	EventItemProcessed  EconomyEventKind = "item_processed"
	EventItemSold       EconomyEventKind = "item_sold"
	EventOrderFulfilled EconomyEventKind = "order_fulfilled"
	EventFairClaimed    EconomyEventKind = "fair_claimed"
	EventFishCaught     EconomyEventKind = "fish_caught"
	EventDecorPlaced    EconomyEventKind = "decor_placed"
	EventUpgrade        EconomyEventKind = "upgrade"
	EventEscrow         EconomyEventKind = "escrow"
	EventTransaction    EconomyEventKind = "transaction"
)

func (k EconomyEventKind) valid() bool {
	switch k {
	case EventItemObtained, EventItemProcessed, EventItemSold, EventOrderFulfilled, EventFairClaimed, EventFishCaught, EventDecorPlaced, EventUpgrade, EventEscrow, EventTransaction:
		return true
	}
	return false
}

// EconomyTransaction consumes all Inputs before adding Outputs; CoinDelta and
// WoodDelta use signed deltas against the canonical wallet and wood ledger.
// SourceID identifies the feature's own stable offer/job/node/placement.
// Feature-specific availability, location and persisted one-time claim state
// must be checked by the caller before preview AND immediately before commit.
// BuildStockAmount denotes an existing placeable build-stock output. V1
// deliberately permits only the audited fair Bench reward.
type BuildStockAmount struct {
	Kind     Kind
	Quantity int
}
type EconomyTransaction struct {
	Inputs, Outputs      []ItemAmount
	BuildStockGrant      *BuildStockAmount `json:",omitempty"`
	CoinDelta, WoodDelta int
	EventKind            EconomyEventKind
	SourceID             string
}
type EconomyQuote struct {
	Transaction                                                             EconomyTransaction
	StockBefore, StockAfter                                                 int
	CoinsBefore, CoinsAfter, WoodBefore, WoodAfter, SlotsBefore, SlotsAfter int
}
type EconomyEvent struct {
	Sequence    uint64
	Minute      int
	Transaction EconomyTransaction
}

var (
	ErrEconomyInvalid  = errors.New("invalid economy transaction")
	ErrEconomyInput    = errors.New("insufficient items")
	ErrEconomyFunds    = errors.New("insufficient coins or wood, or balance limit")
	ErrEconomyCapacity = errors.New("bag capacity exceeded")
	ErrEconomyStale    = errors.New("economy preview expired")
)

// A ticket is transient and state-bound. Copies share a one-shot intent. No
// ticket survives a save/reload. Callers commit then update their feature state
// and consume the returned event before any save. Migration does not replay it.
type EconomyTicket struct{ intent *economyIntent }
type economyIntent struct {
	owner         *State
	economy       *FarmEconomy
	sequence      uint64
	unitEconomy   bool
	before, after map[FarmItem]int
	quote         EconomyQuote
	used          bool
}

func cloneTx(tx EconomyTransaction) EconomyTransaction {
	tx.Inputs = append([]ItemAmount(nil), tx.Inputs...)
	tx.Outputs = append([]ItemAmount(nil), tx.Outputs...)
	if tx.BuildStockGrant != nil {
		grant := *tx.BuildStockGrant
		tx.BuildStockGrant = &grant
	}
	return tx
}
func (t *EconomyTicket) Quote() EconomyQuote {
	if t == nil || t.intent == nil {
		return EconomyQuote{}
	}
	q := t.intent.quote
	q.Transaction = cloneTx(q.Transaction)
	return q
}
func (t *EconomyTicket) Cancel() {
	if t != nil && t.intent != nil {
		t.intent.used = true
	}
}
func aggregateAmounts(lines []ItemAmount) ([]ItemAmount, error) {
	return aggregateAmountsWithLimit(lines, func(FarmItem) int { return BagSlots * StackLimit })
}

// AggregateItemAmounts retains the legacy authored-recipe helper above and
// validates actual state-aware bag quantities for V12 transactions.
func (s *State) AggregateItemAmounts(lines []ItemAmount) ([]ItemAmount, error) {
	return aggregateAmountsWithLimit(lines, s.itemBagLimit)
}
func aggregateAmountsWithLimit(lines []ItemAmount, limit func(FarmItem) int) ([]ItemAmount, error) {
	counts := map[FarmItem]int{}
	for _, a := range lines {
		if !a.Item.valid() || a.Quantity <= 0 || a.Quantity > limit(a.Item)-counts[a.Item] {
			return nil, ErrEconomyInvalid
		}
		counts[a.Item] += a.Quantity
	}
	result := make([]ItemAmount, 0, len(counts))
	for id, n := range counts {
		result = append(result, ItemAmount{id, n})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Item < result[j].Item })
	return result, nil
}
func balanceAfter(before, delta int) (int, bool) {
	const maxInt = int(^uint(0) >> 1)
	if before < 0 || delta < -before || delta > maxInt-before {
		return 0, false
	}
	return before + delta, true
}
func (s *State) PreviewEconomyTransaction(tx EconomyTransaction) (*EconomyTicket, error) {
	if s == nil || s.Economy == nil || s.Economy.Bag == nil || s.Minutes < 0 || !tx.EventKind.valid() || len(tx.SourceID) == 0 || len(tx.SourceID) > 128 || s.Economy.TransactionSeq == ^uint64(0) {
		return nil, ErrEconomyInvalid
	}
	var err error
	tx.Inputs, err = s.AggregateItemAmounts(tx.Inputs)
	if err != nil {
		return nil, err
	}
	tx.Outputs, err = s.AggregateItemAmounts(tx.Outputs)
	if err != nil {
		return nil, err
	}
	if len(tx.Inputs)+len(tx.Outputs) == 0 && tx.CoinDelta == 0 && tx.WoodDelta == 0 && tx.BuildStockGrant == nil {
		return nil, ErrEconomyInvalid
	}
	coins, ok := s.balanceCoinsAfter(s.Coins, tx.CoinDelta)
	if !ok {
		return nil, ErrEconomyFunds
	}
	wood, ok := balanceAfter(s.Wood, tx.WoodDelta)
	if !ok {
		return nil, ErrEconomyFunds
	}
	stockBefore, stockAfter := 0, 0
	if grant := tx.BuildStockGrant; grant != nil {
		if grant.Kind != Bench || grant.Quantity != 1 || tx.EventKind != EventFairClaimed || len(tx.Inputs)+len(tx.Outputs) != 0 || tx.CoinDelta != 0 || tx.WoodDelta != 0 {
			return nil, ErrEconomyInvalid
		}
		stockBefore = s.Stock[grant.Kind]
		stockAfter, ok = balanceAfter(stockBefore, grant.Quantity)
		if !ok {
			return nil, ErrEconomyFunds
		}
	}
	before := maps.Clone(s.Economy.Bag)
	for id, n := range before {
		if !id.valid() || n < 0 || n > s.itemBagLimit(id) {
			return nil, ErrEconomyInvalid
		}
	}
	slots := s.UsedItemSlots(before)
	if slots > BagSlots {
		return nil, ErrEconomyInvalid
	}
	after := maps.Clone(before)
	for _, a := range tx.Inputs {
		if after[a.Item] < a.Quantity {
			return nil, ErrEconomyInput
		}
		after[a.Item] -= a.Quantity
		if after[a.Item] == 0 {
			delete(after, a.Item)
		}
	}
	for _, a := range tx.Outputs {
		if a.Quantity > s.itemBagLimit(a.Item)-after[a.Item] {
			return nil, ErrEconomyCapacity
		}
		after[a.Item] += a.Quantity
	}
	afterSlots := s.UsedItemSlots(after)
	if afterSlots > BagSlots {
		return nil, ErrEconomyCapacity
	}
	q := EconomyQuote{Transaction: cloneTx(tx), StockBefore: stockBefore, StockAfter: stockAfter, CoinsBefore: s.Coins, CoinsAfter: coins, WoodBefore: s.Wood, WoodAfter: wood, SlotsBefore: slots, SlotsAfter: afterSlots}
	return &EconomyTicket{&economyIntent{s, s.Economy, s.Economy.TransactionSeq, s.UnitEconomyActive(), before, after, q, false}}, nil
}
func (s *State) CommitEconomyTransaction(t *EconomyTicket) (EconomyEvent, error) {
	if t == nil || t.intent == nil || t.intent.owner != s || t.intent.used {
		return EconomyEvent{}, ErrEconomyStale
	}
	i := t.intent
	i.used = true
	if s.Economy != i.economy || s.Economy.Bag == nil || s.Economy.TransactionSeq != i.sequence || s.UnitEconomyActive() != i.unitEconomy || s.Coins != i.quote.CoinsBefore || s.Wood != i.quote.WoodBefore || !maps.Equal(s.Economy.Bag, i.before) || s.Minutes < 0 {
		return EconomyEvent{}, ErrEconomyStale
	}
	if grant := i.quote.Transaction.BuildStockGrant; grant != nil && s.Stock[grant.Kind] != i.quote.StockBefore {
		return EconomyEvent{}, ErrEconomyStale
	}
	// All checks precede all mutations. Single-threaded domain only.
	s.Economy.Bag = maps.Clone(i.after)
	s.Coins = i.quote.CoinsAfter
	s.Wood = i.quote.WoodAfter
	if grant := i.quote.Transaction.BuildStockGrant; grant != nil {
		s.Stock[grant.Kind] = i.quote.StockAfter
	}
	s.Economy.TransactionSeq++
	return EconomyEvent{Sequence: s.Economy.TransactionSeq, Minute: s.Minutes, Transaction: cloneTx(i.quote.Transaction)}, nil
}
