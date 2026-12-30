package river

import (
	"cozyfarm.local/golang/internal/world"
	"errors"
	"math"
)

const HiveBuildPrice = 96

func HiveBees(level int) int {
	switch level {
	case 1:
		return 3
	case 2:
		return 5
	case 3:
		return 7
	}
	return 0
}
func HiveUpgradePrice(level int) int {
	switch level {
	case 1:
		return 64
	case 2:
		return 80
	}
	return 0
}

func (s *State) HiveCapacity(level int) int    { return HiveCapacity(level) * s.ItemYield(HoneyItem) }
func (s *State) HiveProduction(level int) int  { return HiveBees(level) * s.ItemYield(HoneyItem) }
func (s *State) HiveBuildCost() int            { return s.CoinScale(HiveBuildPrice) }
func (s *State) HiveUpgradeCost(level int) int { return s.CoinScale(HiveUpgradePrice(level)) }

type HiveView struct {
	ID                                            uint64
	Cell                                          Cell
	Level, Bees, Honey, Capacity, NextReadyMinute int
	CanReturn                                     bool
}

func (s *State) HiveStock() int {
	if s == nil {
		return 0
	}
	return s.Stock[Hive]
}
func (s *State) hiveView(o Object) (HiveView, bool) {
	if s == nil || o.Kind != Hive || o.Hive == nil {
		return HiveView{}, false
	}
	h := o.Hive
	return HiveView{ID: h.ID, Cell: o.Foot, Level: h.Level, Bees: HiveBees(h.Level), Honey: h.Honey, Capacity: s.HiveCapacity(h.Level), NextReadyMinute: h.NextReadyMinute, CanReturn: h.Level == 1 && h.Honey == 0 && s.HiveStock() < MaxHiveStock}, true
}
func (s *State) HiveView(id uint64) (HiveView, bool) {
	if s != nil && id != 0 {
		for _, o := range s.Objects {
			if o.Hive != nil && o.Hive.ID == id {
				return s.hiveView(o)
			}
		}
	}
	return HiveView{}, false
}
func (s *State) HiveViewAt(p Cell) (HiveView, bool) {
	if s == nil || !p.Valid() {
		return HiveView{}, false
	}
	i := s.Index(p)
	if i < 0 || s.Objects[i].Foot != p {
		return HiveView{}, false
	}
	return s.hiveView(s.Objects[i])
}
func (s *State) hasPlacedHive() bool {
	for _, o := range s.Objects {
		if o.Kind == Hive && o.Hive != nil {
			return true
		}
	}
	return false
}
func (s *State) hiveNear(i int) bool {
	if s == nil || s.InTown() || s.InInterior() || i < 0 || i >= len(s.Objects) {
		return false
	}
	o := s.Objects[i]
	d := o.Door()
	return o.Kind == Hive && d.Valid() && s.Player.Y >= o.Anchor().Y+Tile/2 && world.Dist2(s.Player, d.Center()) <= 25*25 && s.routeEdge(s.Player, d.Center())
}

// HiveAtDoor is the exact read-only service reach projection for UI.
func (s *State) HiveAtDoor(id uint64) bool {
	v, ok := s.HiveView(id)
	return ok && s.hiveNear(s.Index(v.Cell))
}

// One absolute configured logical-minute timer per placed hive. A full hive still advances
// its cycle; capacity truncates the current yield and never banks overflow.
func (s *State) advanceHives() {
	if s == nil || s.Hives == nil {
		return
	}
	for i := range s.Objects {
		o := &s.Objects[i]
		if o.Kind != Hive || o.Hive == nil {
			continue
		}
		h := o.Hive
		if h.NextReadyMinute > s.Minutes {
			continue
		}
		cycle := int64(s.HiveCycleMinutes())
		cycles := (int64(s.Minutes)-int64(h.NextReadyMinute))/cycle + 1
		next := int64(h.NextReadyMinute) + cycles*cycle
		room := s.HiveCapacity(h.Level) - h.Honey
		h.Honey += int(min(int64(max(0, room)), cycles*int64(s.HiveProduction(h.Level))))
		h.NextReadyMinute = int(min(next, int64(math.MaxInt32)))
		s.markObjectDirty(i)
	}
}

type HiveAction uint8

const (
	HiveBuy HiveAction = iota + 1
	HivePlace
	HiveMove
	HiveReturn
	HiveCollect
	HiveUpgrade
)

type HiveActionRequest struct {
	Action           HiveAction
	HiveID           uint64
	FromCell, ToCell Cell
	Quantity         int
}
type HiveQuote struct {
	Request                                                                                                                                                   HiveActionRequest
	Hive                                                                                                                                                      HiveView
	Ready                                                                                                                                                     bool
	Reason                                                                                                                                                    string
	StockBefore, StockAfter, CoinsBefore, CoinsAfter, HoneyBefore, HoneyAfter, LevelBefore, LevelAfter, BagBefore, BagAfter, Price, Quantity, NextReadyMinute int
}
type HiveActionResult struct {
	Quote HiveQuote
	Hive  HiveView
}

var (
	ErrHiveUnavailable = errors.New("hive action unavailable")
	ErrHiveStale       = errors.New("hive action preview expired")
)

type hiveIntent struct {
	owner                    *State
	marker                   *HiveState
	economy                  *FarmEconomy
	epoch, zone, seq, nextID uint64
	quote                    HiveQuote
	used                     bool
}
type HiveTicket struct{ intent *hiveIntent }

func (t *HiveTicket) Quote() HiveQuote {
	if t == nil || t.intent == nil {
		return HiveQuote{}
	}
	return t.intent.quote
}
func (t *HiveTicket) Cancel() {
	if t != nil && t.intent != nil {
		t.intent.used = true
	}
}
func (s *State) CancelHiveAction(t *HiveTicket) {
	if t != nil && t.intent != nil && t.intent.owner == s {
		t.Cancel()
	}
}
func (s *State) hiveNextID() uint64 {
	if s.Hives == nil {
		return 0
	}
	return s.Hives.NextHiveID
}
func (s *State) newHive(p Cell) Object {
	return Object{Kind: Hive, Foot: p, Hive: &HiveMeta{ID: s.hiveNextID() + 1, Level: 1, NextReadyMinute: s.Minutes + s.hiveFirstCycleMinutes()}}
}
func (s *State) QuoteHiveAction(req HiveActionRequest) (HiveQuote, error) {
	q := HiveQuote{Request: req}
	fail := func(msg string) (HiveQuote, error) { q.Reason = msg; return q, ErrHiveUnavailable }
	if s == nil || s.Economy == nil || s.InTown() || s.InInterior() || s.Minutes < 0 || s.Coins < 0 {
		return fail("Chỉ ở nông trại")
	}
	q.StockBefore = s.HiveStock()
	q.StockAfter = q.StockBefore
	q.CoinsBefore = s.Coins
	q.CoinsAfter = s.Coins
	q.BagBefore = s.BagQty(HoneyItem)
	q.BagAfter = q.BagBefore
	if q.StockBefore < 0 || q.StockBefore > MaxHiveStock {
		return fail("Kho tổ không hợp lệ")
	}
	if req.Action >= HiveMove && req.Action <= HiveUpgrade {
		v, ok := s.HiveViewAt(req.FromCell)
		if !ok || req.HiveID == 0 || v.ID != req.HiveID {
			return fail("Tổ ong đã đổi")
		}
		q.Hive = v
		q.HoneyBefore = v.Honey
		q.HoneyAfter = v.Honey
		q.LevelBefore = v.Level
		q.LevelAfter = v.Level
		q.NextReadyMinute = v.NextReadyMinute
	}
	switch req.Action {
	case HiveBuy:
		if req.Quantity != 1 || q.StockBefore >= MaxHiveStock || s.Coins < s.HiveBuildCost() || s.Economy.TransactionSeq == math.MaxUint64 {
			return fail("Thiếu xu hoặc kho tổ đã đầy")
		}
		q.Price = s.HiveBuildCost()
		q.Quantity = 1
		q.CoinsAfter -= q.Price
		q.StockAfter++
	case HivePlace:
		if req.Quantity != 0 || req.HiveID != 0 || s.Hives == nil || q.StockBefore < 1 || s.hiveNextID() == math.MaxUint64 || s.Minutes > math.MaxInt32-s.hiveFirstCycleMinutes() {
			return fail("Không thể đặt tổ ong")
		}
		o := s.newHive(req.ToCell)
		if why := s.hivePlacementReason(o, -1); why != "" {
			return fail(why)
		}
		q.StockAfter--
		q.Hive, _ = s.hiveView(o)
		q.Hive.CanReturn = q.StockAfter < MaxHiveStock
		q.LevelAfter = 1
		q.NextReadyMinute = o.Hive.NextReadyMinute
	case HiveMove:
		if req.Quantity != 0 || req.ToCell == req.FromCell {
			return fail("Chọn ô mới")
		}
		i := s.Index(req.FromCell)
		o := s.Objects[i]
		o.Foot = req.ToCell
		if why := s.hivePlacementReason(o, i); why != "" {
			return fail(why)
		}
	case HiveReturn:
		if req.Quantity != 0 || !q.Hive.CanReturn {
			return fail("Chỉ thu hồi tổ cấp 1 không còn mật")
		}
		q.StockAfter++
	case HiveCollect:
		if req.Quantity != 0 || !s.hiveNear(s.Index(req.FromCell)) || q.HoneyBefore <= 0 || !s.CanCarry(HoneyItem, q.HoneyBefore) || s.Economy.TransactionSeq == math.MaxUint64 {
			return fail("Đến cửa tổ, cần mật và túi đủ chỗ")
		}
		q.Quantity = q.HoneyBefore
		q.HoneyAfter = 0
		q.BagAfter += q.Quantity
	case HiveUpgrade:
		q.Price = s.HiveUpgradeCost(q.LevelBefore)
		if req.Quantity != 0 || !s.hiveNear(s.Index(req.FromCell)) || q.Price == 0 || s.Coins < q.Price || s.Economy.TransactionSeq == math.MaxUint64 {
			return fail("Đến cửa tổ, cần đủ xu và tổ chưa tối đa")
		}
		q.CoinsAfter -= q.Price
		q.LevelAfter++
	default:
		return fail("Thao tác không hợp lệ")
	}
	q.Ready = true
	return q, nil
}
func (s *State) BeginHiveAction(req HiveActionRequest) (*HiveTicket, error) {
	q, err := s.QuoteHiveAction(req)
	if err != nil {
		return nil, err
	}
	return &HiveTicket{&hiveIntent{owner: s, marker: s.Hives, economy: s.Economy, epoch: s.structureEpoch, zone: s.treeZoneEpoch, seq: s.Economy.TransactionSeq, nextID: s.hiveNextID(), quote: q}}, nil
}
func (s *State) CommitHiveAction(t *HiveTicket) (HiveActionResult, error) {
	if s == nil || t == nil || t.intent == nil || t.intent.owner != s || t.intent.used {
		return HiveActionResult{}, ErrHiveStale
	}
	i := t.intent
	i.used = true
	if s.Hives != i.marker || s.Economy != i.economy || s.structureEpoch != i.epoch || s.treeZoneEpoch != i.zone || s.Economy.TransactionSeq != i.seq || s.hiveNextID() != i.nextID {
		return HiveActionResult{}, ErrHiveStale
	}
	q, err := s.QuoteHiveAction(i.quote.Request)
	// Same valid placement preview may sit through harmless clock ticks;
	// actual 24h starts at successful placement, not preview.
	if q.Request.Action == HivePlace {
		q.Hive.NextReadyMinute = i.quote.Hive.NextReadyMinute
		q.NextReadyMinute = i.quote.NextReadyMinute
	}
	if err != nil || q != i.quote {
		return HiveActionResult{}, ErrHiveStale
	}
	req := q.Request
	out := HiveActionResult{Quote: q, Hive: q.Hive}
	switch req.Action {
	case HiveBuy:
		s.Coins = q.CoinsAfter
		s.Economy.TransactionSeq++
		s.Stock[Hive] = q.StockAfter
		if s.Hives == nil {
			s.Hives = &HiveState{}
		}
		s.setZoneVersion()
	case HivePlace:
		o := s.newHive(req.ToCell)
		if s.place(o, -1, true, false) != "" {
			return HiveActionResult{}, ErrHiveStale
		}
		s.Hives.NextHiveID = o.Hive.ID
		out.Hive, _ = s.HiveView(o.Hive.ID)
	case HiveMove:
		idx := s.Index(req.FromCell)
		o := s.Objects[idx]
		o.Foot = req.ToCell
		if s.place(o, idx, true, false) != "" {
			return HiveActionResult{}, ErrHiveStale
		}
		out.Hive, _ = s.HiveView(req.HiveID)
	case HiveReturn:
		s.detachObject(s.Index(req.FromCell))
		s.Stock[Hive] = q.StockAfter
		out.Hive = HiveView{}
	case HiveCollect:
		idx := s.Index(req.FromCell)
		tx, err := s.PreviewEconomyTransaction(EconomyTransaction{Outputs: []ItemAmount{{Item: HoneyItem, Quantity: q.Quantity}}, EventKind: EventItemObtained, SourceID: "hive"})
		if err != nil {
			return HiveActionResult{}, err
		}
		if _, err = s.CommitEconomyTransaction(tx); err != nil {
			return HiveActionResult{}, err
		}
		s.Objects[idx].Hive.Honey = 0
		s.markObjectDirty(idx)
		// No durable per-cycle count exists for accumulated honey.
		// One whole-hive drain earns one award, independent of quantity/tier.
		s.AwardXP(XPFor(XPHive, int64(DefaultRealtimeProductionRules().HiveCycleMinutes)))
		out.Hive, _ = s.HiveView(req.HiveID)
	case HiveUpgrade:
		s.Coins = q.CoinsAfter
		s.Economy.TransactionSeq++
		idx := s.Index(req.FromCell)
		s.Objects[idx].Hive.Level = q.LevelAfter
		s.markObjectDirty(idx)
		out.Hive, _ = s.HiveView(req.HiveID)
	}
	return out, nil
}
func (s *State) hivePlacementReason(o Object, moving int) string {
	if !o.Foot.Valid() || Land(o.Foot) != Grass || !o.Door().Valid() || Land(o.Door()) >= Water || farmPortalReserved(o.Door()) {
		return "Chọn cỏ trống và chừa cửa phía nam"
	}
	trial := *s
	trial.Objects = append([]Object(nil), s.Objects...)
	trial.penLayout = penLayoutCache{}
	prior := make(map[int]PenStatus)
	for i, p := range trial.Objects {
		if !p.IsCustomPen() {
			continue
		}
		v, ok := trial.PenStatusAt(i)
		if !ok {
			continue
		}
		prior[i] = v
		for _, cells := range [][]Cell{v.Region, v.Gates, v.ServiceLane, v.TroughCells, v.Anchors} {
			for _, cell := range cells {
				if cell == o.Foot || cell == o.Door() {
					return "Chừa khoảng trống và lối đi chuồng"
				}
			}
		}
	}
	if why := trial.place(o, moving, true, false); why != "" {
		return why
	}
	if _, field := trial.Fields[o.Door().ID()]; field {
		return "Chừa cửa phía nam"
	}
	if trial.Index(o.Door()) >= 0 || !trial.Fits(o.Door().Center()) {
		return "Chừa cửa phía nam"
	}
	for i, old := range prior {
		next, ok := trial.PenStatusAt(i)
		if !ok || old.PenLayoutValid() && (!next.PenLayoutValid() || next.Capacity < old.Capacity || next.AnchorCapacity < old.AnchorCapacity) {
			return "Chừa khoảng trống và lối đi chuồng"
		}
	}
	return ""
}
