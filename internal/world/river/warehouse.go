package river

import (
	"errors"
	"maps"
	"math"
	"sort"

	"cozyfarm.local/golang/internal/world"
)

// WarehouseState is a shared bag-item reserve, not the old per-Shed
// Stored wood ledger. A nil pointer denotes the untouched legacy farm;
// once created it remains durable even when all shared goods are removed.
type WarehouseState struct {
	Goods           map[FarmItem]int `json:"goods,omitempty"`
	NextWarehouseID uint64           `json:"nextWarehouseId,omitempty"`
}

const (
	WarehouseBuildPrice = 72 // proposed balance, shared Acquire hook consumes price
	WarehouseMaxLevel   = 3
)

type WarehouseCost struct{ Coins, Wood, Stone int }

func WarehouseLevelCapacity(level int) int {
	switch level {
	case 1:
		return 36
	case 2:
		return 54
	case 3:
		return 72
	}
	return 0
}

func WarehouseUpgradeCost(level int) (WarehouseCost, bool) {
	switch level {
	case 1:
		return WarehouseCost{72, 12, 4}, true
	case 2:
		return WarehouseCost{108, 20, 8}, true
	}
	return WarehouseCost{}, false
}

// WarehouseUpgradeCost scales authored currency, not construction materials.
func (s *State) WarehouseUpgradeCost(level int) (WarehouseCost, bool) {
	cost, ok := WarehouseUpgradeCost(level)
	if ok {
		cost.Coins = s.CoinScale(cost.Coins)
	}
	return cost, ok
}

func warehouseLevel(o Object) int {
	if o.Kind != Shed {
		return 0
	}
	if o.WarehouseID == 0 && o.WarehouseLevel == 0 {
		return 1
	}
	return o.WarehouseLevel
}

// Call only after successful purchase/craft of warehouse stock, or other
// durable expansion action. The integration owner sets the shared version
// selector; calling this on a read/preview is forbidden.
func (s *State) MarkWarehouseAcquired() {
	if s.Warehouse == nil {
		s.Warehouse = &WarehouseState{}
	}
	s.setZoneVersion()
}

// Proposed identity is read-only. The shared build hook must call before
// placing new stock; reject overflow before changing stock/geometry.
func (s *State) WarehousePlacementID() (uint64, bool) {
	if s == nil || s.Warehouse == nil || s.Warehouse.NextWarehouseID == ^uint64(0) {
		return 0, false
	}
	return s.Warehouse.NextWarehouseID + 1, true
}

// After a validated committed placement, use the fresh ID exactly once.
// Place must reject inbound copied ID/level/payload; do not call on preview.
func (s *State) RecordWarehousePlacement(index int, id uint64) bool {
	fresh, ok := s.WarehousePlacementID()
	if !ok || fresh != id || index < 3 || index >= len(s.Objects) {
		return false
	}
	o := &s.Objects[index]
	if o.Kind != Shed || o.WarehouseID != 0 || o.WarehouseLevel != 0 || o.Stored != 0 {
		return false
	}
	next := *s.Warehouse
	next.NextWarehouseID = id
	o.WarehouseID, o.WarehouseLevel = id, 1
	s.markObjectDirty(index)
	s.Warehouse = &next
	s.setZoneVersion()
	return true
}

func (s *State) WarehouseCapacity() int {
	if s == nil {
		return 0
	}
	cap := 0
	for _, o := range s.Objects {
		cap += WarehouseLevelCapacity(warehouseLevel(o))
	}
	return cap
}

func (s *State) WarehouseQty(i FarmItem) int {
	if s == nil || s.Warehouse == nil || !i.valid() {
		return 0
	}
	return s.Warehouse.Goods[i]
}

func (s *State) WarehouseContents() []ItemAmount {
	if s == nil || s.Warehouse == nil {
		return nil
	}
	out := make([]ItemAmount, 0, len(s.Warehouse.Goods))
	for i, n := range s.Warehouse.Goods {
		if i.valid() && n > 0 {
			out = append(out, ItemAmount{Item: i, Quantity: n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Item < out[j].Item })
	return out
}

func (s *State) warehouseUsed() int {
	if s == nil || s.Warehouse == nil {
		return 0
	}
	return s.UsedItemSlots(s.Warehouse.Goods)
}

func (s *State) warehouseNear(i int) bool {
	if s == nil || s.InTown() || s.InInterior() || i < 0 || i >= len(s.Objects) || s.Objects[i].Kind != Shed {
		return false
	}
	d := s.Objects[i].Door()
	return d.Valid() && world.Dist2(s.Player, d.Center()) <= 25*25 && s.routeEdge(s.Player, d.Center())
}

type WarehouseView struct {
	Placed, Capacity, Used, Free, Level, StoredWood int
	ID                                              uint64
	Near, Starter                                   bool
}

func (s *State) WarehouseView(i int) WarehouseView {
	if s == nil {
		return WarehouseView{}
	}
	v := WarehouseView{Capacity: s.WarehouseCapacity(), Used: s.warehouseUsed()}
	v.Free = max(0, v.Capacity-v.Used)
	for _, o := range s.Objects {
		if o.Kind == Shed {
			v.Placed++
		}
	}
	if i >= 0 && i < len(s.Objects) && s.Objects[i].Kind == Shed {
		o := s.Objects[i]
		v.Level = warehouseLevel(o)
		v.ID = o.WarehouseID
		v.StoredWood = o.Stored
		v.Near = s.warehouseNear(i)
		v.Starter = i == 1
	}
	return v
}

// Warehouse storage can exceed bag slot count by many buildings. Bound
// additions to portable item quantity before multiplying a large free-slot
// count. Ordinary transfers use the same per-item stack-room helper as bag.
func (s *State) warehouseItemRoom(item FarmItem, have, freeSlots int) int {
	limit := s.ItemStackLimit(item)
	if !item.valid() || limit <= 0 || have < 0 || freeSlots < 0 || int64(have) > math.MaxInt32 {
		return 0
	}
	room64 := int64(freeSlots) * int64(limit)
	if rem := have % limit; rem != 0 {
		room64 += int64(limit - rem)
	}
	if room64 > math.MaxInt32 {
		return math.MaxInt32 - have
	}
	return min(math.MaxInt32-have, s.ItemStackRoom(item, have, freeSlots))
}

func (s *State) WarehouseMaxDeposit(i int, item FarmItem) int {
	if s == nil || !item.valid() || !s.warehouseNear(i) || s.Economy == nil || s.Economy.Bag == nil {
		return 0
	}
	v := s.WarehouseView(i)
	return max(0, min(s.BagQty(item), s.warehouseItemRoom(item, s.WarehouseQty(item), v.Free)))
}

func (s *State) WarehouseMaxWithdraw(i int, item FarmItem) int {
	if s == nil || !item.valid() || !s.warehouseNear(i) || s.Economy == nil || s.Economy.Bag == nil {
		return 0
	}
	return max(0, min(s.WarehouseQty(item), s.ItemStackRoom(item, s.BagQty(item), max(0, BagSlots-s.UsedBagSlots()))))
}

// Capacity check for shared build return integration. Starter Shed remains
// protected and legacy wood must be removed first. Paid tiers cannot be
// silently converted into generic tier-one stock (move instead).
type WarehouseReturnReason uint8

const (
	WarehouseReturnReady WarehouseReturnReason = iota
	WarehouseReturnInvalid
	WarehouseReturnStarter
	WarehouseReturnUpgraded
	WarehouseReturnLegacyWood
	WarehouseReturnCapacity
)

type WarehouseReturnView struct {
	WarehouseView
	AfterCapacity, MustFree int
	Allowed                 bool
	Reason                  WarehouseReturnReason
}

// WarehouseReturnPreview is a pure capacity/reclaim read model. The common
// return ticket must bind this snapshot and resolve/revalidate at commit.
func (s *State) WarehouseReturnPreview(i int) WarehouseReturnView {
	v := s.WarehouseView(i)
	out := WarehouseReturnView{WarehouseView: v, AfterCapacity: v.Capacity, Reason: WarehouseReturnInvalid}
	if s == nil || i < 0 || i >= len(s.Objects) || s.Objects[i].Kind != Shed {
		return out
	}
	out.AfterCapacity = max(0, v.Capacity-WarehouseLevelCapacity(v.Level))
	out.MustFree = max(0, v.Used-out.AfterCapacity)
	if i == 1 {
		out.Reason = WarehouseReturnStarter
		return out
	}
	if i < 3 || v.ID == 0 || s.ValidateWarehouse() != nil {
		return out
	}
	if v.Level != 1 {
		out.Reason = WarehouseReturnUpgraded
		return out
	}
	if v.StoredWood != 0 {
		out.Reason = WarehouseReturnLegacyWood
		return out
	}
	if out.MustFree > 0 {
		out.Reason = WarehouseReturnCapacity
		return out
	}
	out.Allowed = true
	out.Reason = WarehouseReturnReady
	return out
}
func (s *State) CanReturnWarehouse(i int) bool { return s.WarehouseReturnPreview(i).Allowed }

// ValidateWarehouse is pure and must run on both load and write. An untouched
// starter stays level 1 without an assigned ID. Any extra Shed must already
// have a durable, unique ID. Nil marker with new stock/objects is invalid.
func (s *State) ValidateWarehouse() error {
	bad := errors.New("dữ liệu kho chung không hợp lệ")
	if s == nil || s.Stock[Shed] < 0 {
		return bad
	}
	if len(s.Objects) < 2 || s.Objects[1].Kind != Shed {
		return bad
	}
	if s.Warehouse == nil && s.Stock[Shed] != 0 {
		return bad
	}
	seen := map[uint64]bool{}
	for i, o := range s.Objects {
		if o.Kind != Shed {
			if o.WarehouseID != 0 || o.WarehouseLevel != 0 {
				return bad
			}
			continue
		}
		if o.Stored < 0 {
			return bad
		}
		if o.WarehouseID == 0 {
			if i != 1 || o.WarehouseLevel != 0 {
				return bad
			}
			continue
		}
		if s.Warehouse == nil || o.WarehouseID > s.Warehouse.NextWarehouseID || seen[o.WarehouseID] || WarehouseLevelCapacity(o.WarehouseLevel) == 0 {
			return bad
		}
		seen[o.WarehouseID] = true
	}
	if s.Warehouse == nil {
		return nil
	}
	capacity := s.WarehouseCapacity()
	used := 0
	for item, n := range s.Warehouse.Goods {
		limit := s.ItemStackLimit(item)
		if !item.valid() || limit <= 0 || n <= 0 || int64(n) > int64(capacity)*int64(limit) || s.UnitEconomyActive() && int64(n) > math.MaxInt32 {
			return bad
		}
		count := s.ItemSlotCount(item, n)
		if count > capacity-used {
			return bad
		}
		used += count
	}
	return nil
}

type WarehouseAction uint8

const (
	WarehouseDeposit WarehouseAction = iota + 1
	WarehouseWithdraw
	WarehouseUpgrade
)

type WarehouseActionReason uint8

const (
	WarehouseAvailable WarehouseActionReason = iota
	WarehouseInvalid
	WarehouseFar
	WarehouseQuantity
	WarehouseFull
	WarehouseBag
	WarehouseFunds
	WarehouseMaterials
	WarehouseMaxTier
	WarehouseCounterLimit
)

type WarehouseQuote struct {
	WarehouseView
	Action                                     WarehouseAction
	Item                                       FarmItem
	Quantity, Index                            int
	Door                                       Cell
	Minute                                     int
	BeforeUsed, AfterUsed, BeforeCap, AfterCap int
	Bag, Stored, BagAfter, StoredAfter         int
	Coins, Wood, Stone                         int
	Cost                                       WarehouseCost
	NewLevel                                   int
	Enabled                                    bool
	Reason                                     WarehouseActionReason
}

var (
	ErrWarehouseUnavailable = errors.New("warehouse action unavailable")
	ErrWarehouseStale       = errors.New("warehouse preview expired")
)

func (s *State) QuoteWarehouseAction(i int, a WarehouseAction, item FarmItem, n int) WarehouseQuote {
	v := s.WarehouseView(i)
	q := WarehouseQuote{WarehouseView: v, Action: a, Item: item, Quantity: n, Index: i, BeforeUsed: v.Used, AfterUsed: v.Used, BeforeCap: v.Capacity, AfterCap: v.Capacity, NewLevel: v.Level, Reason: WarehouseInvalid}
	if s == nil || s.Economy == nil || s.Economy.Bag == nil || i < 0 || i >= len(s.Objects) || s.Objects[i].Kind != Shed || v.Level < 1 || v.Level > WarehouseMaxLevel || s.ValidateWarehouse() != nil {
		return q
	}
	q.Door = s.Objects[i].Door()
	q.Minute = s.Minutes
	q.Coins = s.Coins
	q.Wood = s.Wood
	q.Stone = s.BagQty(StoneItem)
	if !v.Near {
		q.Reason = WarehouseFar
		return q
	}
	nextID := uint64(0)
	if s.Warehouse != nil {
		nextID = s.Warehouse.NextWarehouseID
	}
	if s.Economy.TransactionSeq == ^uint64(0) || (v.ID == 0 && nextID == ^uint64(0)) {
		q.Reason = WarehouseCounterLimit
		return q
	}
	if a == WarehouseUpgrade {
		if n != 0 {
			q.Reason = WarehouseQuantity
			return q
		}
		cost, ok := s.WarehouseUpgradeCost(v.Level)
		if !ok {
			q.Reason = WarehouseMaxTier
			return q
		}
		q.Cost = cost
		q.NewLevel = v.Level + 1
		q.AfterCap = v.Capacity - WarehouseLevelCapacity(v.Level) + WarehouseLevelCapacity(q.NewLevel)
		if q.Coins < cost.Coins {
			q.Reason = WarehouseFunds
			return q
		}
		if q.Wood < cost.Wood || q.Stone < cost.Stone {
			q.Reason = WarehouseMaterials
			return q
		}
	} else {
		if !item.valid() || n <= 0 {
			q.Reason = WarehouseQuantity
			return q
		}
		q.Bag = s.BagQty(item)
		q.Stored = s.WarehouseQty(item)
		q.BagAfter = q.Bag
		q.StoredAfter = q.Stored
		switch a {
		case WarehouseDeposit:
			if n > q.Bag {
				q.Reason = WarehouseBag
				return q
			}
			if n > s.WarehouseMaxDeposit(i, item) {
				q.Reason = WarehouseFull
				return q
			}
			q.BagAfter -= n
			q.StoredAfter += n
		case WarehouseWithdraw:
			if n > q.Stored {
				q.Reason = WarehouseQuantity
				return q
			}
			if n > s.WarehouseMaxWithdraw(i, item) {
				q.Reason = WarehouseBag
				return q
			}
			q.BagAfter += n
			q.StoredAfter -= n
		default:
			return q
		}
		q.AfterUsed = v.Used - s.ItemSlotCount(item, q.Stored) + s.ItemSlotCount(item, q.StoredAfter)
	}
	q.Enabled = true
	q.Reason = WarehouseAvailable
	return q
}

type WarehouseTicket struct{ intent *warehouseIntent }
type warehouseIntent struct {
	owner              *State
	economy            *FarmEconomy
	pool               *WarehouseState
	before             map[FarmItem]int
	nextID, seq, epoch uint64
	player             world.Vec
	quote              WarehouseQuote
	payment            *EconomyTicket
	used               bool
}

func (t *WarehouseTicket) Quote() WarehouseQuote {
	if t == nil || t.intent == nil {
		return WarehouseQuote{Reason: WarehouseInvalid}
	}
	return t.intent.quote
}
func (t *WarehouseTicket) Cancel() {
	if t != nil && t.intent != nil {
		t.intent.used = true
		if t.intent.payment != nil {
			t.intent.payment.Cancel()
		}
	}
}

func (s *State) BeginWarehouseAction(i int, a WarehouseAction, item FarmItem, n int) (*WarehouseTicket, error) {
	q := s.QuoteWarehouseAction(i, a, item, n)
	if !q.Enabled {
		return nil, ErrWarehouseUnavailable
	}
	tx := EconomyTransaction{SourceID: "warehouse-transfer", EventKind: EventTransaction}
	switch a {
	case WarehouseDeposit:
		tx.Inputs = []ItemAmount{{Item: item, Quantity: n}}
	case WarehouseWithdraw:
		tx.Outputs = []ItemAmount{{Item: item, Quantity: n}}
	case WarehouseUpgrade:
		tx.SourceID = "warehouse-upgrade"
		tx.EventKind = EventUpgrade
		tx.CoinDelta = -q.Cost.Coins
		tx.WoodDelta = -q.Cost.Wood
		tx.Inputs = []ItemAmount{{Item: StoneItem, Quantity: q.Cost.Stone}}
	}
	payment, err := s.PreviewEconomyTransaction(tx)
	if err != nil {
		return nil, err
	}
	next := uint64(0)
	var before map[FarmItem]int
	if s.Warehouse != nil {
		next = s.Warehouse.NextWarehouseID
		before = maps.Clone(s.Warehouse.Goods)
	}
	return &WarehouseTicket{&warehouseIntent{owner: s, economy: s.Economy, pool: s.Warehouse, before: before, nextID: next, seq: s.Economy.TransactionSeq, epoch: s.structureEpoch, player: s.Player, quote: q, payment: payment}}, nil
}

func (s *State) CommitWarehouseAction(t *WarehouseTicket) (WarehouseQuote, error) {
	var invalid WarehouseQuote
	if s == nil || t == nil || t.intent == nil || t.intent.owner != s || t.intent.used {
		return invalid, ErrWarehouseStale
	}
	w := t.intent
	w.used = true
	if s.Economy == nil || s.Economy != w.economy || s.Economy.TransactionSeq != w.seq || s.Warehouse != w.pool || s.structureEpoch != w.epoch || s.Player != w.player {
		return invalid, ErrWarehouseStale
	}
	if s.Warehouse != nil && (s.Warehouse.NextWarehouseID != w.nextID || !maps.Equal(s.Warehouse.Goods, w.before)) {
		return invalid, ErrWarehouseStale
	}
	q := s.QuoteWarehouseAction(w.quote.Index, w.quote.Action, w.quote.Item, w.quote.Quantity)
	if !q.Enabled || q != w.quote {
		return invalid, ErrWarehouseStale
	}
	next := WarehouseState{NextWarehouseID: w.nextID, Goods: maps.Clone(w.before)}
	if next.Goods == nil {
		next.Goods = make(map[FarmItem]int)
	}
	o := s.Objects[q.Index]
	if o.WarehouseID == 0 {
		next.NextWarehouseID++
		o.WarehouseID = next.NextWarehouseID
		o.WarehouseLevel = 1
	}
	if q.Action == WarehouseUpgrade {
		o.WarehouseLevel = q.NewLevel
	} else {
		if q.StoredAfter == 0 {
			delete(next.Goods, q.Item)
		} else {
			next.Goods[q.Item] = q.StoredAfter
		}
	}
	if _, err := s.CommitEconomyTransaction(w.payment); err != nil {
		return invalid, err
	}
	s.Objects[q.Index] = o
	s.markObjectDirty(q.Index)
	s.Warehouse = &next
	s.setZoneVersion()
	return q, nil
}
