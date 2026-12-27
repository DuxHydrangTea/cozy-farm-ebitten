package domain

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// LivestockResult extends the legacy single-item result only for these
// commands. Quantities represent actual V12 units, not production lots.
type ResultItem struct {
	ItemID   int `json:"item_id"`
	Quantity int `json:"quantity"`
}
type LivestockResult struct {
	Items      []ResultItem `json:"items,omitempty"`
	FeedDelta  int          `json:"feed_delta,omitempty"`
	FeedAfter  *int         `json:"feed_after,omitempty"`
	CoinDelta  int          `json:"coin_delta,omitempty"`
	Level      *int         `json:"level,omitempty"`
	StoredLeft int          `json:"stored_left"`
}

func exactPen(s *r.State, p protocol.PenTargetPayload) (int, bool) {
	if s == nil || !s.UnitEconomyActive() || s.InTown() || s.InInterior() {
		return -1, false
	}
	foot := r.At(p.Row, p.Col)
	if !foot.Valid() {
		return -1, false
	}
	i := s.Index(foot)
	ref, ok := s.PenRefAt(i)
	if !ok || ref.Foot != foot || ref.ID != p.PenID {
		return -1, false
	}
	// Zero is only the nil metadata legacy Standard identity, not a
	// wildcard for a purchased or converted pen.
	if p.PenID == 0 && s.Objects[i].Pen != nil {
		return -1, false
	}
	return i, s.PenAtDoor(ref)
}

func applyPenFeed(s *r.State, p protocol.PenTargetPayload) (Result, error) {
	return feedExactPen(s, p, false)
}
func applyPenFeedNext(s *r.State, p protocol.PenTargetPayload) (Result, error) {
	return feedExactPen(s, p, true)
}
func feedExactPen(s *r.State, p protocol.PenTargetPayload, next bool) (Result, error) {
	i, ok := exactPen(s, p)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	before := s.PlanPenFeed(i)
	n := before.ToMax
	if next {
		n = before.ForDawn
	}
	if n <= 0 {
		return Result{}, ErrInvalidAction
	}
	var added int
	if next {
		added = s.FeedPenForDawn(i)
	} else {
		added = s.FeedPen(i)
	}
	if added != n || s.Objects[i].Feed-before.Trough != added || before.Bag-s.BagQty(r.RationItem) != added {
		return Result{}, ErrInvalidAction
	}
	feedAfter := s.Objects[i].Feed
	return Result{Affected: 1, Quantity: added, Livestock: &LivestockResult{FeedDelta: added, FeedAfter: &feedAfter, StoredLeft: s.PenCollection(i).Stored()}}, nil
}

func applyPenCollect(s *r.State, p protocol.PenTargetPayload) (Result, error) {
	i, ok := exactPen(s, p)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	plan := s.PenCollection(i)
	if plan.Stored() <= 0 {
		return Result{}, ErrInvalidAction
	}
	if plan.Taken() <= 0 {
		return Result{}, ErrBagFull
	}
	productBefore, legacyBefore := s.BagQty(plan.Item), s.BagQty(r.LegacyItem)
	got := s.CollectPenYield(i)
	if got != plan || s.BagQty(plan.Item)-productBefore != got.ProductToBag || s.BagQty(r.LegacyItem)-legacyBefore != got.LegacyToBag || s.PenCollection(i).Stored() != got.Left() {
		return Result{}, ErrInvalidAction
	}
	res := Result{Affected: 1, Quantity: got.Taken(), Livestock: &LivestockResult{StoredLeft: got.Left()}}
	if got.ProductToBag > 0 {
		res.Livestock.Items = append(res.Livestock.Items, ResultItem{int(got.Item), got.ProductToBag})
	}
	if got.LegacyToBag > 0 {
		res.Livestock.Items = append(res.Livestock.Items, ResultItem{int(r.LegacyItem), got.LegacyToBag})
	}
	if len(res.Livestock.Items) == 1 {
		id := res.Livestock.Items[0].ItemID
		res.ItemID = &id
	}
	return res, nil
}

func exactHive(s *r.State, p protocol.HiveTargetPayload) (r.HiveView, bool) {
	if s == nil || !s.UnitEconomyActive() || s.InTown() || s.InInterior() || p.HiveID == 0 {
		return r.HiveView{}, false
	}
	foot := r.At(p.Row, p.Col)
	v, ok := s.HiveViewAt(foot)
	return v, ok && v.Cell == foot && v.ID == p.HiveID && s.HiveAtDoor(v.ID)
}
func applyHiveCollect(s *r.State, p protocol.HiveTargetPayload) (Result, error) {
	v, ok := exactHive(s, p)
	if !ok || v.Honey <= 0 {
		return Result{}, ErrInvalidAction
	}
	if !s.CanCarry(r.HoneyItem, v.Honey) {
		return Result{}, ErrBagFull
	}
	before := s.BagQty(r.HoneyItem)
	req := r.HiveActionRequest{Action: r.HiveCollect, HiveID: v.ID, FromCell: v.Cell}
	ticket, err := s.BeginHiveAction(req)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	out, err := s.CommitHiveAction(ticket)
	if err != nil || out.Hive.ID != v.ID || out.Hive.Honey != 0 || out.Quote.Quantity != v.Honey || s.BagQty(r.HoneyItem)-before != v.Honey {
		return Result{}, ErrInvalidAction
	}
	id := int(r.HoneyItem)
	return Result{Affected: 1, ItemID: &id, Quantity: v.Honey, Livestock: &LivestockResult{Items: []ResultItem{{id, v.Honey}}, StoredLeft: out.Hive.Honey}}, nil
}
func applyHiveUpgrade(s *r.State, p protocol.HiveTargetPayload) (Result, error) {
	v, ok := exactHive(s, p)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	before := s.Coins
	req := r.HiveActionRequest{Action: r.HiveUpgrade, HiveID: v.ID, FromCell: v.Cell}
	ticket, err := s.BeginHiveAction(req)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	out, err := s.CommitHiveAction(ticket)
	if err != nil || out.Hive.ID != v.ID || out.Hive.Level != v.Level+1 || out.Hive.Honey != v.Honey || out.Hive.NextReadyMinute != v.NextReadyMinute || before-s.Coins != out.Quote.Price || out.Quote.Price <= 0 {
		return Result{}, ErrInvalidAction
	}
	level := out.Hive.Level
	return Result{Affected: 1, Livestock: &LivestockResult{Level: &level, CoinDelta: -out.Quote.Price, StoredLeft: out.Hive.Honey}}, nil
}
