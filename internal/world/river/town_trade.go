package river

// Trade is local to a specific shop in town. Shipping, orders, construction
// stock and pen reserves are never another source of goods for a town sale.
type TownTradeMode uint8

const (
	TownBuy TownTradeMode = iota + 1
	TownSell
)

func (m TownTradeMode) Service() string {
	switch m {
	case TownBuy:
		return "seed_shop"
	case TownSell:
		return "produce_market"
	}
	return ""
}
func TownUnitPrice(m TownTradeMode, i FarmItem) int {
	switch m {
	case TownBuy:
		if i == RationItem {
			return FeedUnitPrice
		}
		if i.valid() && i >= seedBase && i < seedBase+FarmItem(cropCount) {
			return SeedPrice(Crop(i - seedBase))
		}
	case TownSell:
		// Price returns zero for seeds, feed and gaps in the persistent item IDs.
		return i.Price()
	}
	return 0
}

// TownUnitPrice returns the price in the current economy's units.
func (s *State) TownUnitPrice(m TownTradeMode, i FarmItem) int {
	if s == nil || !s.UnitEconomyActive() {
		return TownUnitPrice(m, i)
	}
	switch m {
	case TownBuy:
		if i == RationItem {
			return s.CoinScale(FeedUnitPrice)
		}
		if i.valid() && i >= seedBase && i < seedBase+FarmItem(cropCount) {
			return s.SeedUnitPrice(Crop(i - seedBase))
		}
	case TownSell:
		return s.ItemPrice(i)
	}
	return 0
}
func (s *State) TownTradeItems(m TownTradeMode) []FarmItem {
	if s == nil || s.Economy == nil || s.Economy.Bag == nil || !s.InTown() || m.Service() == "" || s.NearbyTownService() != m.Service() {
		return nil
	}
	out := make([]FarmItem, 0, 32)
	for i := FarmItem(0); i < FarmItemCount; i++ {
		if s.TownUnitPrice(m, i) > 0 && (m == TownBuy || s.BagQty(i) > 0) {
			out = append(out, i)
		}
	}
	return out
}

type TownTradeQuote struct {
	Mode                                           TownTradeMode
	Item                                           FarmItem
	Venue                                          string
	Unit, Limit, Quantity, Total                   int
	WalletBefore, WalletAfter, BagBefore, BagAfter int
	Reason                                         string
}

func (q TownTradeQuote) Ready() bool {
	return q.Reason == "" && q.Quantity > 0 && q.Unit > 0 && q.Total > 0
}
func (s *State) QuoteTownTrade(m TownTradeMode, i FarmItem, wanted int) TownTradeQuote {
	q := TownTradeQuote{Mode: m, Item: i, Unit: s.TownUnitPrice(m, i)}
	if s == nil || s.Economy == nil || s.Economy.Bag == nil {
		q.Reason = "Túi nông sản chưa sẵn sàng."
		return q
	}
	q.WalletBefore = s.Coins
	q.WalletAfter = s.Coins
	q.BagBefore = s.BagQty(i)
	q.BagAfter = q.BagBefore
	service := m.Service()
	if service == "" || !s.InTown() || s.NearbyTownService() != service {
		q.Reason = "Hãy đứng trước đúng quầy."
		return q
	}
	q.Venue = s.NearbyVenue()
	if q.Venue == "" || q.Unit <= 0 {
		q.Reason = "Mặt hàng này không giao dịch ở đây."
		return q
	}
	if s.Coins < 0 || s.Coins > s.CoinBalanceLimit() || q.BagBefore < 0 {
		q.Reason = "Số dư không hợp lệ."
		return q
	}
	if wanted <= 0 {
		q.Reason = "Chọn ít nhất 1 món."
		return q
	}
	switch m {
	case TownBuy:
		room := s.BagSpace(i).ItemRoom
		q.Limit = min(room, s.Coins/q.Unit)
		if q.Limit <= 0 {
			if room <= 0 {
				q.Reason = "Túi không còn chỗ cho món này."
			} else {
				q.Reason = "Chưa đủ xu mua một món."
			}
			return q
		}
	case TownSell:
		q.Limit = min(q.BagBefore, (s.CoinBalanceLimit()-s.Coins)/q.Unit)
		if q.Limit <= 0 {
			if q.BagBefore == 0 {
				q.Reason = "Trong túi không còn món này."
			} else {
				q.Reason = "Ví không thể nhận thêm xu."
			}
			return q
		}
	}
	q.Quantity = min(wanted, q.Limit)
	var ok bool
	q.Total, ok = checkedCommerceProduct(q.Quantity, q.Unit, s.CoinBalanceLimit())
	if !ok {
		q.Reason = "Giá trị giao dịch vượt giới hạn."
		return q
	}
	if m == TownBuy {
		q.WalletAfter -= q.Total
		q.BagAfter += q.Quantity
	} else {
		q.WalletAfter += q.Total
		q.BagAfter -= q.Quantity
	}
	return q
}

// TownTradeTicket belongs to one live review and is deliberately not a save
// field. Copies share one intent. Revalidate both venue and inventory/coins
// before mutation so a changed preview is never charged at a new quantity.
type TownTradeTicket struct{ intent *townTradeIntent }
type townTradeIntent struct {
	owner *State
	quote TownTradeQuote
	used  bool
}

func (s *State) BeginTownTrade(m TownTradeMode, item FarmItem, wanted int) *TownTradeTicket {
	q := s.QuoteTownTrade(m, item, wanted)
	if !q.Ready() {
		return nil
	}
	return &TownTradeTicket{&townTradeIntent{owner: s, quote: q}}
}
func (t *TownTradeTicket) Quote() TownTradeQuote {
	if t == nil || t.intent == nil {
		return TownTradeQuote{}
	}
	return t.intent.quote
}
func (t *TownTradeTicket) Cancel() {
	if t != nil && t.intent != nil {
		t.intent.used = true
	}
}
func (s *State) CommitTownTrade(t *TownTradeTicket) bool {
	if t == nil || t.intent == nil || t.intent.used || t.intent.owner != s {
		return false
	}
	t.intent.used = true
	q := t.Quote()
	if !q.Ready() || s.QuoteTownTrade(q.Mode, q.Item, q.Quantity) != q {
		return false
	}
	if q.Mode == TownBuy {
		if q.Item == RationItem {
			return s.BuyFeed(q.Quantity)
		}
		return s.BuySeeds(Crop(q.Item-seedBase), q.Quantity)
	}
	if !s.exchange(q.Item, q.Quantity, 0, 0) {
		return false
	}
	s.Coins += q.Total
	return true
}
