package river

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const ResidentOrderSlots = 2 // The existing LocalOrder is the third board entry.
const residentOrderMaxQuantity = BagSlots * StackLimit
const residentOrderMaxUnitPrice = 1000000
const residentOrderMaxWeight = 10000

// ResidentOrderTemplate is authored data, independent of LocalOrder and the
// progress snapshot. IDs must remain stable even if names/prices change.
type ResidentOrderTemplate struct {
	ID, ResidentID, UnlockKey          string
	Requirements                       []LocalOrderLine
	Weight, PremiumPercent, BonusCoins int
	RewardItem                         *LocalOrderLine
}

// The first catalog uses only IDs confirmed in the shipped town and existing
// FarmItem catalog. No new artwork is assumed. Future fish/recipes can be
// added after their item registry and unlock contracts are available.
func DefaultResidentOrderTemplates() []ResidentOrderTemplate {
	return []ResidentOrderTemplate{
		{ID: "thao-kitchen", ResidentID: "thao", Requirements: []LocalOrderLine{{EggItem, 2}, {FlourItem, 1}}, Weight: 3, PremiumPercent: 120, BonusCoins: 2},
		{ID: "thao-cheese", ResidentID: "thao", Requirements: []LocalOrderLine{{CheeseItem, 1}, {ProduceItem(CropTomato), 2}}, Weight: 2, PremiumPercent: 120, BonusCoins: 2},
		{ID: "tu-vegetables", ResidentID: "tu", Requirements: []LocalOrderLine{{ProduceItem(CropCarrot), 3}, {ProduceItem(CropCabbage), 1}}, Weight: 3, PremiumPercent: 115, BonusCoins: 2},
		{ID: "tu-grain", ResidentID: "tu", Requirements: []LocalOrderLine{{ProduceItem(CropCorn), 2}, {ProduceItem(CropWheat), 2}}, Weight: 3, PremiumPercent: 115, BonusCoins: 2},
		{ID: "hoa-omelette", ResidentID: KitchenChef, UnlockKey: "kitchen", Requirements: []LocalOrderLine{{OmeletteItem, 1}}, Weight: 2, PremiumPercent: 120, BonusCoins: 1},
		{ID: "hoa-bread", ResidentID: KitchenChef, UnlockKey: "kitchen-bread", Requirements: []LocalOrderLine{{BreadItem, 1}}, Weight: 2, PremiumPercent: 115},
		{ID: "hoa-salad", ResidentID: KitchenChef, UnlockKey: "kitchen-salad", Requirements: []LocalOrderLine{{SaladItem, 1}}, Weight: 2, PremiumPercent: 115},
		{ID: "hoa-fish-dish", ResidentID: KitchenChef, UnlockKey: "kitchen-fish-dish", Requirements: []LocalOrderLine{{CookedFishItem, 1}}, Weight: 2, PremiumPercent: 115},
		{ID: "hoa-fruit-tart", ResidentID: KitchenChef, UnlockKey: "kitchen-fruit-tart", Requirements: []LocalOrderLine{{FruitTartItem, 1}}, Weight: 2, PremiumPercent: 115},
		{ID: "hoa-fruit", ResidentID: "hoa", Requirements: []LocalOrderLine{{ProduceItem(CropStrawberry), 2}, {ProduceItem(CropRedBerry), 2}}, Weight: 2, PremiumPercent: 125, BonusCoins: 1},
		{ID: "lien-produce", ResidentID: "lien", Requirements: []LocalOrderLine{{ProduceItem(CropTomato), 2}, {ProduceItem(CropCucumber), 2}}, Weight: 3, PremiumPercent: 120, BonusCoins: 2},
	}
}

// At the integration boundary these predicates will be supplied by B0 and
// town interaction. Unlock checks do not read the bag: a player may see an
// attainable order before harvesting its ingredients.
type ResidentOrderEligibility struct {
	ResidentExists func(string) bool
	ResidentMet    func(string) bool
	ItemUnlocked   func(FarmItem) bool
	UnlockMet      func(string) bool
}

type ResidentOrderNeed struct {
	Item                FarmItem
	Quantity, UnitPrice int
	LegacyLotPrice      int `json:"legacyLotPrice,omitempty"`
}

// Terms are frozen at generation, including the unit prices and reward.
// Migration may change the catalog without changing a player's pinned offer.
type ResidentOrderOffer struct {
	ID, TemplateID, ResidentID              string
	CycleDay                                int
	Needs                                   []ResidentOrderNeed
	PremiumPercent, BonusCoins, RewardCoins int
	RewardItem                              *LocalOrderLine
	Pinned, Fulfilled                       bool
}

type ResidentOrderBook struct {
	Initialized   bool
	UnitEconomy   bool `json:"unitEconomy,omitempty"`
	RealtimeCarry bool `json:"realtimeCarry,omitempty"` // initial -1→0 alignment preserves historic offer IDs
	Day           int
	Offers        []ResidentOrderOffer
}

func residentOrderID(templateID string, day int) string {
	return "resident-order/" + templateID + "/" + strconv.Itoa(day)
}

func validResidentOrderKey(s string) bool {
	if len(s) == 0 || len(s) > 96 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func residentOrderReward(needs []ResidentOrderNeed, premium, bonus int) (int, bool) {
	if len(needs) == 0 || len(needs) > BagSlots || premium < 115 || premium > 125 || bonus < 0 || bonus > 10 {
		return 0, false
	}
	seen := make(map[FarmItem]bool, len(needs))
	var raw int64
	slots := 0
	for _, n := range needs {
		if !n.Item.valid() || seen[n.Item] || n.Quantity <= 0 || n.Quantity > residentOrderMaxQuantity || n.UnitPrice <= 0 || n.UnitPrice > residentOrderMaxUnitPrice {
			return 0, false
		}
		seen[n.Item] = true
		slots += slotCount(n.Quantity)
		if slots > BagSlots {
			return 0, false
		}
		raw += int64(n.Quantity) * int64(n.UnitPrice)
	}
	// Round half up. Int64 bounds hold for the validated quantity, price and
	// line counts; reject values that do not fit the wallet's native int.
	total := (raw*int64(premium)+50)/100 + int64(bonus)
	if total <= raw || total > int64(int(^uint(0)>>1)) {
		return 0, false
	}
	return int(total), true
}

func validResidentRewardItem(line *LocalOrderLine) bool {
	return line == nil || line.Item.valid() && line.Quantity > 0 && line.Quantity <= residentOrderMaxQuantity
}

func residentOrderCopyLine(line *LocalOrderLine) *LocalOrderLine {
	if line == nil {
		return nil
	}
	v := *line
	return &v
}

func residentOrderCopyOffer(o ResidentOrderOffer) ResidentOrderOffer {
	o.Needs = slices.Clone(o.Needs)
	o.RewardItem = residentOrderCopyLine(o.RewardItem)
	return o
}

func residentOrderTerms(t ResidentOrderTemplate, day int, price func(FarmItem) int) (ResidentOrderOffer, error) {
	if !validResidentOrderKey(t.ID) || !validResidentOrderKey(t.ResidentID) || t.UnlockKey != "" && !validResidentOrderKey(t.UnlockKey) ||
		t.Weight < 1 || t.Weight > residentOrderMaxWeight || !validResidentRewardItem(t.RewardItem) || price == nil {
		return ResidentOrderOffer{}, fmt.Errorf("invalid resident order template %q", t.ID)
	}
	o := ResidentOrderOffer{ID: residentOrderID(t.ID, day), TemplateID: t.ID, ResidentID: t.ResidentID, CycleDay: day,
		PremiumPercent: t.PremiumPercent, BonusCoins: t.BonusCoins, RewardItem: residentOrderCopyLine(t.RewardItem)}
	for _, n := range t.Requirements {
		if !n.Item.valid() {
			return ResidentOrderOffer{}, fmt.Errorf("invalid item in %s", t.ID)
		}
		o.Needs = append(o.Needs, ResidentOrderNeed{Item: n.Item, Quantity: n.Quantity, UnitPrice: price(n.Item)})
	}
	if len(o.ID) > 128 {
		return ResidentOrderOffer{}, fmt.Errorf("resident offer ID too long")
	}
	var ok bool
	o.RewardCoins, ok = residentOrderReward(o.Needs, o.PremiumPercent, o.BonusCoins)
	if !ok {
		return ResidentOrderOffer{}, fmt.Errorf("invalid reward or requirements in %s", t.ID)
	}
	return o, nil
}

func residentOrderTemplateEligible(t ResidentOrderTemplate, e ResidentOrderEligibility) bool {
	if e.ResidentMet == nil || !e.ResidentMet(t.ResidentID) || e.ItemUnlocked == nil ||
		t.UnlockKey != "" && (e.UnlockMet == nil || !e.UnlockMet(t.UnlockKey)) {
		return false
	}
	for _, n := range t.Requirements {
		if !e.ItemUnlocked(n.Item) {
			return false
		}
	}
	return t.RewardItem == nil || e.ItemUnlocked(t.RewardItem.Item)
}

// Validate checks a decoded snapshot without refreshing or mutating it. A
// retired catalog entry may survive while pinned, but its stored terms must
// remain internally consistent. Game code should reject invalid save data.
func (b ResidentOrderBook) Validate(nowDay int, states ...*State) error {
	s := recipeUnitState(states)
	if b.UnitEconomy != (b.Initialized && s != nil && s.UnitEconomyActive()) {
		return fmt.Errorf("invalid resident economy denomination")
	}
	if nowDay < -1 {
		return fmt.Errorf("invalid care day")
	}
	if !b.Initialized {
		if b.Day != 0 || b.RealtimeCarry || len(b.Offers) != 0 {
			return fmt.Errorf("uninitialized resident orders have progress")
		}
		return nil
	}
	if b.Day < -1 || b.Day > nowDay || len(b.Offers) > ResidentOrderSlots || b.RealtimeCarry && b.Day != 0 {
		return fmt.Errorf("invalid resident order book day/size")
	}
	ids, templates, residents := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, o := range b.Offers {
		reward, ok := residentOrderRewardFor(s, o)
		if !ok || reward != o.RewardCoins || !validResidentRewardItemFor(s, o.RewardItem) || !validResidentOrderKey(o.TemplateID) || !validResidentOrderKey(o.ResidentID) ||
			o.CycleDay < -1 || o.CycleDay > b.Day || o.ID != residentOrderID(o.TemplateID, o.CycleDay) || len(o.ID) > 128 ||
			ids[o.ID] || templates[o.TemplateID] || residents[o.ResidentID] || (o.CycleDay < b.Day && !o.Pinned && !o.Fulfilled && !(b.RealtimeCarry && o.CycleDay == -1 && b.Day == 0)) || (o.Pinned && o.Fulfilled) {
			return fmt.Errorf("invalid resident order offer %q", o.ID)
		}
		ids[o.ID], templates[o.TemplateID], residents[o.ResidentID] = true, true, true
	}
	return nil
}

type residentOrderCandidate struct {
	template ResidentOrderTemplate
	offer    ResidentOrderOffer
}

// Advance rotates at most once per care day. Previous fulfilled/unpinned
// offers disappear, pinned offers occupy a slot until delivery/unpin. There is
// no catch-up reward or extra draw when several days were skipped.
func (b *ResidentOrderBook) Advance(day int, farmSeed uint64, catalog []ResidentOrderTemplate, elig ResidentOrderEligibility, price func(FarmItem) int, states ...*State) error {
	s := recipeUnitState(states)
	if b == nil {
		return fmt.Errorf("nil resident order book")
	}
	if err := b.Validate(day, s); err != nil {
		return err
	}
	if b.Initialized && b.Day == day {
		return nil
	}
	if elig.ResidentExists == nil || len(catalog) > 1024 {
		return fmt.Errorf("missing resident registry or oversized catalog")
	}
	next := ResidentOrderBook{Initialized: true, Day: day, UnitEconomy: s != nil && s.UnitEconomyActive()}
	usedTemplates, usedResidents := map[string]bool{}, map[string]bool{}
	for _, o := range b.Offers {
		if o.Pinned && !o.Fulfilled {
			next.Offers = append(next.Offers, residentOrderCopyOffer(o))
			usedTemplates[o.TemplateID], usedResidents[o.ResidentID] = true, true
		}
	}
	seen := map[string]bool{}
	var candidates []residentOrderCandidate
	for _, t := range catalog {
		o, err := residentOrderTerms(t, day, price)
		if err == nil && next.UnitEconomy {
			o, err = s.scaleResidentOffer(o)
		}
		if err != nil {
			return err
		}
		if seen[t.ID] || !elig.ResidentExists(t.ResidentID) {
			return fmt.Errorf("unknown resident or duplicate template %q", t.ID)
		}
		seen[t.ID] = true
		if !usedTemplates[t.ID] && !usedResidents[t.ResidentID] && residentOrderTemplateEligible(t, elig) {
			candidates = append(candidates, residentOrderCandidate{t, o})
		}
	}
	slices.SortFunc(candidates, func(a, b residentOrderCandidate) int { return strings.Compare(a.template.ID, b.template.ID) })
	for len(next.Offers) < ResidentOrderSlots && len(candidates) > 0 {
		total := 0
		for _, c := range candidates {
			total += c.template.Weight
		}
		key := fmt.Sprintf("resident-orders/%d/%d/%d", farmSeed, day, len(next.Offers))
		digest := sha256.Sum256([]byte(key))
		pick := int(binary.LittleEndian.Uint64(digest[:8]) % uint64(total))
		index := 0
		for ; index < len(candidates)-1; index++ {
			pick -= candidates[index].template.Weight
			if pick < 0 {
				break
			}
		}
		chosen := candidates[index]
		next.Offers = append(next.Offers, chosen.offer)
		candidates = slices.DeleteFunc(candidates, func(c residentOrderCandidate) bool { return c.template.ResidentID == chosen.template.ResidentID })
	}
	if err := next.Validate(day, s); err != nil {
		return err
	}
	*b = next
	return nil
}

func (b *ResidentOrderBook) find(id string) int {
	if b == nil {
		return -1
	}
	for i, o := range b.Offers {
		if o.ID == id {
			return i
		}
	}
	return -1
}

// View is a detached UI snapshot; editing its lines cannot modify the book.
func (b *ResidentOrderBook) View() []ResidentOrderOffer {
	if b == nil {
		return nil
	}
	out := make([]ResidentOrderOffer, len(b.Offers))
	for i, o := range b.Offers {
		out[i] = residentOrderCopyOffer(o)
	}
	return out
}

// Pin has no side effect on inventory or money. Dropping a carried offer
// expires it immediately, without rerolling an extra order that day.
func (b *ResidentOrderBook) Pin(id string, pinned bool) bool {
	i := b.find(id)
	if i < 0 || b.Offers[i].Fulfilled {
		return false
	}
	if !pinned && b.Offers[i].CycleDay < b.Day {
		b.Offers = slices.Delete(b.Offers, i, i+1)
	} else {
		b.Offers[i].Pinned = pinned
	}
	return true
}

// ResidentOrderTransaction is the exact all-or-nothing request used by an
// integration adapter. Input references bag inventory only (not escrow).
type ResidentOrderTransaction struct {
	OfferID, ResidentID string
	Inputs              []LocalOrderLine
	Coins               int
	RewardItem          *LocalOrderLine
}

// Implement on the B0 transaction contract. Preview must not mutate state;
// Commit must revalidate and either commit everything exactly once or do
// nothing. Emit order_fulfilled only after Fulfill returns a committed event.
type ResidentOrderWallet interface {
	BagQty(FarmItem) int
	PreviewResidentOrder(ResidentOrderTransaction) bool
	CommitResidentOrder(ResidentOrderTransaction) bool
}

type ResidentOrderQuote struct {
	OfferID  string
	BoardDay int
	Offer    ResidentOrderOffer
	Have     []int
	Ready    bool
}

func residentOrderTransaction(o ResidentOrderOffer) ResidentOrderTransaction {
	tx := ResidentOrderTransaction{OfferID: o.ID, ResidentID: o.ResidentID, Coins: o.RewardCoins, RewardItem: residentOrderCopyLine(o.RewardItem)}
	for _, n := range o.Needs {
		tx.Inputs = append(tx.Inputs, LocalOrderLine{n.Item, n.Quantity})
	}
	return tx
}

// canInteract is the resolved board or NPC interaction, not a wall-clock
// deadline. The adapter may use a central board independent of NPC routines.
func (b *ResidentOrderBook) Quote(id string, nowDay int, canInteract bool, wallet ResidentOrderWallet, states ...*State) (ResidentOrderQuote, bool) {
	i := b.find(id)
	if i < 0 || wallet == nil || b.Day != nowDay || b.Validate(nowDay, states...) != nil {
		return ResidentOrderQuote{}, false
	}
	o := b.Offers[i]
	q := ResidentOrderQuote{OfferID: id, BoardDay: b.Day, Offer: residentOrderCopyOffer(o), Ready: canInteract && !o.Fulfilled}
	for _, n := range o.Needs {
		have := wallet.BagQty(n.Item)
		q.Have = append(q.Have, have)
		if have < n.Quantity {
			q.Ready = false
		}
	}
	if q.Ready {
		q.Ready = wallet.PreviewResidentOrder(residentOrderTransaction(o))
	}
	return q, true
}

func residentOrderSameOffer(a, b ResidentOrderOffer) bool {
	ra, rb := a.RewardItem, b.RewardItem
	rewardsEqual := ra == nil && rb == nil || ra != nil && rb != nil && *ra == *rb
	return rewardsEqual && a.ID == b.ID && a.TemplateID == b.TemplateID && a.ResidentID == b.ResidentID && a.CycleDay == b.CycleDay &&
		a.PremiumPercent == b.PremiumPercent && a.BonusCoins == b.BonusCoins && a.RewardCoins == b.RewardCoins && a.Pinned == b.Pinned && a.Fulfilled == b.Fulfilled && slices.Equal(a.Needs, b.Needs)
}

type ResidentOrderFulfilled struct {
	OfferID, ResidentID string
	Day, Coins          int
}

// Fulfill never trusts a caller's reward/requirements. Recompute the quote
// from the book and current bag, reject any stale or edited preview, then
// dispatch the current transaction. Status advances only on commit success.
func (b *ResidentOrderBook) Fulfill(q ResidentOrderQuote, nowDay int, canInteract bool, wallet ResidentOrderWallet, states ...*State) (ResidentOrderFulfilled, bool) {
	current, ok := b.Quote(q.OfferID, nowDay, canInteract, wallet, states...)
	if !ok || !q.Ready || !current.Ready || q.BoardDay != current.BoardDay || !slices.Equal(q.Have, current.Have) || !residentOrderSameOffer(q.Offer, current.Offer) {
		return ResidentOrderFulfilled{}, false
	}
	i := b.find(q.OfferID)
	o := b.Offers[i]
	if !wallet.CommitResidentOrder(residentOrderTransaction(o)) {
		return ResidentOrderFulfilled{}, false
	}
	b.Offers[i].Pinned = false
	b.Offers[i].Fulfilled = true
	return ResidentOrderFulfilled{OfferID: o.ID, ResidentID: o.ResidentID, Day: nowDay, Coins: o.RewardCoins}, true
}
