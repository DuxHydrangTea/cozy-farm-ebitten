package domain

import (
	"math"
	"reflect"
	"slices"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// These optional receipts report actual committed state. Existing M1 and
// collection/feed/upgrade response JSON remains byte-for-byte unchanged.
type PenMutationResult struct {
	PenID      uint64 `json:"pen_id"`
	Row        int    `json:"row"`
	Col        int    `json:"col"`
	AnimalID   int    `json:"animal_id,omitempty"`
	Kind       int    `json:"kind"`
	Level      int    `json:"level"`
	Mode       int    `json:"mode"`
	Herd       int    `json:"herd"`
	Capacity   int    `json:"capacity"`
	Feed       int    `json:"feed"`
	Stored     int    `json:"stored"`
	CoinsDelta int    `json:"coin_delta"`
	WoodDelta  int    `json:"wood_delta"`
	StoneDelta int    `json:"stone_delta"`
	FenceDelta int    `json:"fence_delta"`
	GateDelta  int    `json:"gate_delta"`
}
type HiveMutationResult struct {
	HiveID          uint64 `json:"hive_id,omitempty"`
	Row             int    `json:"row"`
	Col             int    `json:"col"`
	Level           int    `json:"level"`
	Honey           int    `json:"honey"`
	Capacity        int    `json:"capacity"`
	NextReadyMinute int    `json:"next_ready_minute"`
	StockDelta      int    `json:"stock_delta"`
	CoinDelta       int    `json:"coin_delta"`
}

func penProjection(s *r.State, i int) (PenMutationResult, bool) {
	v, ok := s.PenStatusAt(i)
	if !ok {
		return PenMutationResult{}, false
	}
	o := s.Objects[i]
	return PenMutationResult{PenID: v.Ref.ID, Row: o.Foot.Row, Col: o.Foot.Col, Kind: int(o.Kind), Level: v.Level, Mode: int(v.Mode), Herd: len(o.Herd), Capacity: v.Capacity, Feed: o.Feed, Stored: s.PenCollection(i).Stored()}, true
}
func applyPenBuy(s *r.State, p protocol.PenTargetPayload) (Result, error) {
	return commitExactPenAction(s, p, r.PenBuyAnimal)
}
func applyPenUpgrade(s *r.State, p protocol.PenTargetPayload) (Result, error) {
	return commitExactPenAction(s, p, r.PenUpgrade)
}
func applyPenConvert(s *r.State, p protocol.PenConvertPayload) (Result, error) {
	if !p.Confirm {
		return Result{}, ErrInvalidAction
	}
	return commitExactPenAction(s, protocol.PenTargetPayload{Row: p.Row, Col: p.Col, PenID: p.PenID}, r.PenConvertCustom)
}
func commitExactPenAction(s *r.State, p protocol.PenTargetPayload, act r.PenAction) (Result, error) {
	i, ok := exactPen(s, p)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	if act == r.PenBuyAnimal && int64(s.NextAnimal) >= math.MaxInt32 {
		return Result{}, ErrInvalidAction
	}
	ref, ok := s.PenRefAt(i)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	old := s.Objects[i]
	herd := slices.Clone(old.Herd)
	// The conversion domain chooses a new foot and fence/gate arrangement.
	// Capture its actual quote now, not a client-proposed footprint.
	target := old.Foot
	if act == r.PenConvertCustom {
		plan, reason := s.PreviewPenConversion(ref)
		if reason != r.PenReady {
			return Result{}, ErrInvalidAction
		}
		target = plan.ProposedFoot
	}
	coins, wood, stone := s.Coins, s.Wood, s.BagQty(r.StoneItem)
	fence, gate := s.Stock[r.Fence], s.Stock[r.Gate]
	nextAnimal, nextPen, seq := s.NextAnimal, s.NextPenID, s.Economy.TransactionSeq
	t, err := s.BeginPenAction(ref, act)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	q, err := s.CommitPenAction(t)
	if err != nil || q.Action != act || !q.Enabled {
		return Result{}, ErrInvalidAction
	}
	idx := s.Index(target)
	if idx < 0 || idx >= len(s.Objects) {
		return Result{}, ErrInvalidAction
	}
	o := s.Objects[idx]
	out, ok := penProjection(s, idx)
	if !ok || o.Kind != old.Kind || o.Foot != target || o.Feed != old.Feed || o.LegacyGoods != old.LegacyGoods || o.Stored != old.Stored || o.Work != old.Work || o.Level != old.Level || o.Pen == nil ||
		(ref.ID != 0 && (o.Pen.ID != ref.ID || s.NextPenID != nextPen)) || (ref.ID == 0 && (o.Pen.ID != nextPen+1 || s.NextPenID != o.Pen.ID)) ||
		s.Economy.TransactionSeq != seq+1 || out.Capacity != q.NewCapacity || out.Level != q.NewLevel {
		return Result{}, ErrInvalidAction
	}
	out.CoinsDelta = s.Coins - coins
	out.WoodDelta = s.Wood - wood
	out.StoneDelta = s.BagQty(r.StoneItem) - stone
	out.FenceDelta = s.Stock[r.Fence] - fence
	out.GateDelta = s.Stock[r.Gate] - gate
	if out.CoinsDelta != -q.Cost.Coins || out.WoodDelta != -q.Cost.Wood || out.StoneDelta != -q.Cost.Stone ||
		out.FenceDelta != -q.RequiredFence || out.GateDelta != -q.RequiredGate {
		return Result{}, ErrInvalidAction
	}
	if act == r.PenBuyAnimal {
		if s.NextAnimal != nextAnimal+1 || len(o.Herd) != len(herd)+1 || !slices.Equal(o.Herd[:len(herd)], herd) {
			return Result{}, ErrInvalidAction
		}
		a := o.Herd[len(herd)]
		if a.ID != s.NextAnimal || a.LifeStage != r.AnimalJuvenile || a.Goods != 0 || a.NextReadyMinute <= s.Minutes {
			return Result{}, ErrInvalidAction
		}
		out.AnimalID = a.ID
	} else {
		if s.NextAnimal != nextAnimal || !slices.Equal(o.Herd, herd) {
			return Result{}, ErrInvalidAction
		}
	}
	if (act == r.PenConvertCustom && o.Pen.Mode != r.PenCustom) || (act != r.PenConvertCustom && o.Pen.Mode != q.Mode) {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Pen: &out}, nil
}
func applyPenRetire(s *r.State, p protocol.PenRetirePayload) (Result, error) {
	if !p.Confirm || p.AnimalID <= 0 || int64(p.AnimalID) > math.MaxInt32 {
		return Result{}, ErrInvalidAction
	}
	i, ok := exactPen(s, protocol.PenTargetPayload{Row: p.Row, Col: p.Col, PenID: p.PenID})
	if !ok {
		return Result{}, ErrInvalidAction
	}
	ref, ok := s.PenRefAt(i)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	old := s.Objects[i]
	remaining := make([]r.Animal, 0, len(old.Herd))
	for _, a := range old.Herd {
		if a.ID != p.AnimalID {
			remaining = append(remaining, a)
		}
	}
	if len(remaining)+1 != len(old.Herd) {
		return Result{}, ErrInvalidAction
	}
	coins, wood, stone, seq, stock, nextAnimal, nextPen := s.Coins, s.Wood, s.BagQty(r.StoneItem), s.Economy.TransactionSeq, s.Stock, s.NextAnimal, s.NextPenID
	t, err := s.BeginPenRetire(ref, p.AnimalID)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	q, err := s.CommitPenRetire(t)
	if err != nil || !q.Enabled || q.AnimalID != p.AnimalID {
		return Result{}, ErrInvalidAction
	}
	o := s.Objects[i]
	old.Herd = o.Herd
	if !reflect.DeepEqual(o, old) || !slices.Equal(o.Herd, remaining) || s.Coins != coins || s.Wood != wood || s.BagQty(r.StoneItem) != stone || s.Stock != stock ||
		s.NextAnimal != nextAnimal || s.NextPenID != nextPen || s.Economy.TransactionSeq != seq+1 {
		return Result{}, ErrInvalidAction
	}
	out, ok := penProjection(s, i)
	if !ok || out.PenID != ref.ID {
		return Result{}, ErrInvalidAction
	}
	out.AnimalID = p.AnimalID
	return Result{Affected: 1, Pen: &out}, nil
}

func applyHiveBuy(s *r.State, _ protocol.HiveBuyPayload) (Result, error) {
	if !farmBuildContext(s) {
		return Result{}, ErrInvalidAction
	}
	return commitHiveBuild(s, r.HiveActionRequest{Action: r.HiveBuy, Quantity: 1})
}
func applyHivePlace(s *r.State, p protocol.TilePayload) (Result, error) {
	cell := r.At(p.Row, p.Col)
	if !treeReach(s, cell) {
		return Result{}, ErrInvalidAction
	}
	return commitHiveBuild(s, r.HiveActionRequest{Action: r.HivePlace, ToCell: cell})
}
func applyHiveMove(s *r.State, p protocol.HiveMovePayload) (Result, error) {
	from, to := r.At(p.From.Row, p.From.Col), r.At(p.To.Row, p.To.Col)
	if !treeReach(s, from) || !treeReach(s, to) {
		return Result{}, ErrInvalidAction
	}
	return commitHiveBuild(s, r.HiveActionRequest{Action: r.HiveMove, HiveID: p.HiveID, FromCell: from, ToCell: to})
}
func applyHiveReturn(s *r.State, p protocol.HiveReturnPayload) (Result, error) {
	cell := r.At(p.Row, p.Col)
	if !p.Confirm || !treeReach(s, cell) {
		return Result{}, ErrInvalidAction
	}
	return commitHiveBuild(s, r.HiveActionRequest{Action: r.HiveReturn, HiveID: p.HiveID, FromCell: cell})
}
func commitHiveBuild(s *r.State, req r.HiveActionRequest) (Result, error) {
	if !farmBuildContext(s) {
		return Result{}, ErrInvalidAction
	}
	stock, coins, wood, bag, seq, count := s.HiveStock(), s.Coins, s.Wood, s.BagQty(r.HoneyItem), s.Economy.TransactionSeq, len(s.Objects)
	previous := r.HiveView{}
	if s.Hives != nil {
		previous.ID = s.Hives.NextHiveID
	}
	var original r.HiveView
	if req.Action == r.HiveMove || req.Action == r.HiveReturn {
		v, ok := s.HiveViewAt(req.FromCell)
		if !ok || v.ID != req.HiveID {
			return Result{}, ErrInvalidAction
		}
		original = v
	}
	t, err := s.BeginHiveAction(req)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	out, err := s.CommitHiveAction(t)
	if err != nil || !out.Quote.Ready || s.HiveStock() != out.Quote.StockAfter || s.Coins != out.Quote.CoinsAfter || s.Wood != wood || s.BagQty(r.HoneyItem) != bag {
		return Result{}, ErrInvalidAction
	}
	q := out.Quote
	v := out.Hive
	switch req.Action {
	case r.HiveBuy:
		if s.HiveStock() != stock+1 || coins-s.Coins != s.HiveBuildCost() || q.Price != s.HiveBuildCost() || len(s.Objects) != count || s.Economy.TransactionSeq != seq+1 || s.Hives == nil || s.Hives.NextHiveID != previous.ID {
			return Result{}, ErrInvalidAction
		}
	case r.HivePlace:
		actual, ok := s.HiveView(v.ID)
		if !ok || v != actual || v.Cell != req.ToCell || v.ID != previous.ID+1 || v.Level != 1 || v.Honey != 0 || v.NextReadyMinute <= s.Minutes || s.HiveStock() != stock-1 || len(s.Objects) != count+1 || s.Hives.NextHiveID != v.ID || s.Coins != coins || s.Economy.TransactionSeq != seq {
			return Result{}, ErrInvalidAction
		}
	case r.HiveMove:
		original.Cell = req.ToCell
		actual, ok := s.HiveView(req.HiveID)
		if !ok || actual != original || v != actual || s.HiveStock() != stock || s.Hives.NextHiveID != previous.ID || s.Coins != coins || s.Economy.TransactionSeq != seq || len(s.Objects) != count {
			return Result{}, ErrInvalidAction
		}
	case r.HiveReturn:
		if _, ok := s.HiveView(req.HiveID); ok || s.HiveStock() != stock+1 || s.Hives.NextHiveID != previous.ID || s.Coins != coins || s.Economy.TransactionSeq != seq || len(s.Objects) != count-1 {
			return Result{}, ErrInvalidAction
		}
		v = original // receipt identifies exactly the returned object, not a replacement
	default:
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Hive: &HiveMutationResult{HiveID: v.ID, Row: v.Cell.Row, Col: v.Cell.Col, Level: v.Level, Honey: v.Honey, Capacity: v.Capacity, NextReadyMinute: v.NextReadyMinute, StockDelta: s.HiveStock() - stock, CoinDelta: s.Coins - coins}}, nil
}
