package river

import (
	"errors"
	"fmt"
	"math"
	"slices"

	rivercontent "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
)

// One additive save record, absent on legacy/new farms until a real meeting.
// The rotation seed is captured once from the farm, not the weather RNG every
// time an offer is viewed. Saved book terms survive catalog edits and reload.
type ResidentOrderProgress struct {
	RotationSeed uint64
	Met          map[string]bool
	Book         ResidentOrderBook
	ChefOrders   uint8 `json:"chefOrders,omitempty"`
}

const residentOrderMaxMet = 256

var ErrResidentOrderStale = errors.New("resident order preview expired")

func (p *ResidentOrderProgress) validate(day int, states ...*State) error {
	if p == nil {
		return nil
	}
	if p.ChefOrders > 2 || p.ChefOrders != 0 && !p.Met[KitchenChef] {
		return fmt.Errorf("invalid chef order milestone")
	}
	if len(p.Met) == 0 || len(p.Met) > residentOrderMaxMet {
		return fmt.Errorf("invalid met resident list")
	}
	for id, met := range p.Met {
		if !met || !validResidentOrderKey(id) {
			return fmt.Errorf("invalid met resident %q", id)
		}
	}
	if err := p.Book.Validate(day, states...); err != nil {
		return err
	}
	for _, o := range p.Book.Offers {
		if !p.Met[o.ResidentID] {
			return fmt.Errorf("offer without prior resident meeting")
		}
	}
	return nil
}

// ResidentOrderName uses the actual current town registry. A retired pinned
// offer remains deliverable at the central market with its stable ID.
func ResidentOrderName(id string) string {
	for _, n := range rivercontent.Active().Town.Residents {
		if n.ID == id {
			return n.Name
		}
	}
	return "Cư dân " + id
}
func residentOrderExists(id string) bool {
	for _, n := range rivercontent.Active().Town.Residents {
		if n.ID == id {
			return true
		}
	}
	return false
}

// A real greeting is explicitly selected by the player from the actual
// rendered town life frame, with the same collision/reach as other town
// interactions. Ambient speech and sampling this projection are read-only.
// Shop counters and the exit retain priority; do not steal their input.
func (s *State) NearbyResidentGreeting(subtick int) string {
	return s.NearbyResidentGreetingAt(LegacyTownPoseTime(subtick))
}
func (s *State) NearbyResidentGreetingAt(clock TownPoseTime) string {
	if s == nil || !s.InTown() || s.TownVisit.Zone != activeTownID() || s.NearTravel() {
		return ""
	}
	service := s.NearbyTownService()
	if service != "" {
		return ""
	}
	f := s.TownLifeAt(clock, false)
	if !f.Enabled {
		return s.NearbyResident()
	}
	best, id := math.Inf(1), ""
	for i := 0; i < f.Count; i++ {
		a := f.Actors[i]
		d := world.Dist2(s.Player, a.Pos)
		if a.Opacity == 1 && !a.Merchant && (d < best || d == best && a.ID < id) && townNear(s.Player, a.Pos) {
			best, id = d, a.ID
		}
	}
	return id
}
func (s *State) ResidentMet(id string) bool {
	return s != nil && s.Economy != nil && s.Economy.ResidentOrders != nil && s.Economy.ResidentOrders.Met[id]
}
func (s *State) recordResidentMeeting(id string) bool {
	if s == nil || s.Economy == nil || !validResidentOrderKey(id) || !residentOrderExists(id) || s.ResidentMet(id) {
		return false
	}
	if s.Economy.ResidentOrders == nil {
		s.Economy.ResidentOrders = &ResidentOrderProgress{RotationSeed: uint64(s.Seed), Met: map[string]bool{}}
	}
	p := s.Economy.ResidentOrders
	if p.Met == nil || len(p.Met) >= residentOrderMaxMet {
		return false
	}
	p.Met[id] = true
	return true
}

// GreetResident is the explicit E/X action; callers must not call on render or
// an ambient bubble. Returns actual resident identity even when already met.
func (s *State) GreetResident(subtick int) (id string, first bool) {
	return s.GreetResidentAt(LegacyTownPoseTime(subtick))
}
func (s *State) GreetResidentAt(clock TownPoseTime) (id string, first bool) {
	id = s.NearbyResidentGreetingAt(clock)
	if id != "" {
		first = s.recordResidentMeeting(id)
		s.recordAffinityTalk(id)
	}
	return
}

// Opening the real shop is a genuine introduction to its resident. This
// validates the same public approach and does not grant goods or money.
func (s *State) nearbyCounterResident() string {
	if s == nil || !s.InTown() || s.NearTravel() {
		return ""
	}
	f := s.nearbyTownFixture()
	if f == nil || f.Service != "seed_shop" && f.Service != "produce_market" {
		return ""
	}
	for _, n := range rivercontent.Active().Town.Residents {
		if n.Venue == f.ID && !rivercontent.Active().TownLife.Passive(n.ID) {
			return n.ID
		}
	}
	return ""
}

func (s *State) MeetResidentAtCounter() (id string, first bool) {
	id = s.nearbyCounterResident()
	if id != "" {
		first = s.recordResidentMeeting(id)
		if s.NearbyAffinityResident(0) == id {
			s.recordAffinityTalk(id)
		}
	}
	return
}

// All current produce/animal/old processed items in the catalog are
// attainable with the existing game systems; no invented fish/material
// requirement. New locked products use explicit unlock predicates later.
func residentOrderItemUnlocked(i FarmItem) bool {
	v, ok := FarmItemInfo(i)
	return i != HoneyItem && ok && v.Sellable && (v.Category == CategoryProduce || v.Category == CategoryAnimal || v.Category == CategoryProcessed)
}
func residentOrderBasePrice(i FarmItem) int {
	v, ok := FarmItemInfo(i)
	if !ok || !v.Sellable {
		return 0
	}
	return v.BasePrice
}

// Run from the actual board opening and dawn settlement, never Draw.
// Before a first eligible meeting there is no book to rotate. Unknown NPCs
// in a custom town do not generate orders; previously pinned offers survive.
func (s *State) RefreshResidentOrders() error {
	if s == nil || s.Economy == nil {
		return nil
	}
	p := s.Economy.ResidentOrders
	if p == nil {
		return nil
	}
	day := s.EconomyClock().DawnDay
	if err := p.validate(day, s); err != nil {
		return err
	}
	catalog := DefaultResidentOrderTemplates()
	catalog = slices.DeleteFunc(catalog, func(t ResidentOrderTemplate) bool { return !residentOrderExists(t.ResidentID) })
	elig := ResidentOrderEligibility{ResidentExists: residentOrderExists, ResidentMet: s.ResidentMet, ItemUnlocked: residentOrderItemUnlocked, UnlockMet: func(key string) bool {
		if s.Economy.Kitchen == nil {
			return false
		}
		var recipe CookingID
		switch key {
		case "kitchen":
			recipe = CookingOmelette
		case "kitchen-bread":
			recipe = CookingBread
		case "kitchen-salad":
			recipe = CookingSalad
		case "kitchen-fish-dish":
			recipe = CookingFishDish
		case "kitchen-fruit-tart":
			recipe = CookingFruitTart
		default:
			return false
		}
		c, ok := CookingCandidateByID(recipe)
		return ok && s.KitchenUnlocks().Allows(c.Unlock)
	}}
	if !p.Book.Initialized && !slices.ContainsFunc(catalog, func(t ResidentOrderTemplate) bool { return residentOrderTemplateEligible(t, elig) }) {
		return nil
	}
	return p.Book.Advance(day, p.RotationSeed, catalog, elig, residentOrderBasePrice, s)
}
func (s *State) ResidentOffers() []ResidentOrderOffer {
	if s == nil || s.Economy == nil || s.Economy.ResidentOrders == nil {
		return nil
	}
	return s.Economy.ResidentOrders.Book.View()
}
func (s *State) PinResidentOffer(id string, pinned bool) bool {
	if s == nil || s.Economy == nil || s.Economy.ResidentOrders == nil {
		return false
	}
	b := &s.Economy.ResidentOrders.Book
	if b.Day != s.EconomyClock().DawnDay || s.Economy.ResidentOrders.validate(b.Day, s) != nil {
		return false
	}
	return b.Pin(id, pinned)
}

// View and pin from anywhere, deliver at the existing produce market
// approach so independent resident routines never gate a reward.
func (s *State) AtResidentOrderBoard() bool {
	return s != nil && s.InTown() && !s.NearTravel() && s.NearbyTownService() == "produce_market"
}

// The shared board keeps its existing market delivery rule. Only the
// actual restaurant offer may additionally be delivered at the kitchen.
func (s *State) residentOrderDeliveryAt(id string) bool {
	if s.AtResidentOrderBoard() {
		return true
	}
	if !s.AtKitchen() || s.Economy == nil || s.Economy.ResidentOrders == nil {
		return false
	}
	book := &s.Economy.ResidentOrders.Book
	i := book.find(id)
	if i < 0 {
		return false
	}
	o := book.Offers[i]
	return chefRestaurantOffer(o.TemplateID) && o.ResidentID == KitchenChef
}

func chefRestaurantOffer(id string) bool {
	switch id {
	case "hoa-omelette", "hoa-bread", "hoa-salad", "hoa-fish-dish", "hoa-fruit-tart":
		return true
	}
	return false
}

func residentEconomyTransaction(tx ResidentOrderTransaction) EconomyTransaction {
	b := EconomyTransaction{CoinDelta: tx.Coins, EventKind: EventOrderFulfilled, SourceID: tx.OfferID}
	for _, line := range tx.Inputs {
		b.Inputs = append(b.Inputs, ItemAmount(line))
	}
	if tx.RewardItem != nil {
		b.Outputs = []ItemAmount{ItemAmount(*tx.RewardItem)}
	}
	return b
}

type residentOrderEconomyWallet struct {
	s       *State
	capture bool
	ticket  *EconomyTicket
	err     error
	event   EconomyEvent
}

func (w *residentOrderEconomyWallet) BagQty(i FarmItem) int { return w.s.BagQty(i) }
func (w *residentOrderEconomyWallet) PreviewResidentOrder(tx ResidentOrderTransaction) bool {
	t, err := w.s.PreviewEconomyTransaction(residentEconomyTransaction(tx))
	w.err = err
	if err != nil {
		return false
	}
	if w.capture {
		w.ticket = t
	} else {
		t.Cancel()
	}
	return true
}
func (w *residentOrderEconomyWallet) CommitResidentOrder(tx ResidentOrderTransaction) bool {
	if w.ticket == nil {
		return false
	}
	want := residentEconomyTransaction(tx)
	in, err := recipeAggregateAmounts(w.s, want.Inputs)
	if err != nil {
		return false
	}
	out, err := recipeAggregateAmounts(w.s, want.Outputs)
	if err != nil {
		return false
	}
	got := w.ticket.Quote().Transaction
	if got.SourceID != want.SourceID || got.EventKind != want.EventKind || got.CoinDelta != want.CoinDelta || got.WoodDelta != 0 ||
		!slices.Equal(got.Inputs, in) || !slices.Equal(got.Outputs, out) {
		return false
	}
	w.event, w.err = w.s.CommitEconomyTransaction(w.ticket)
	return w.err == nil
}

// A UI quote is a read-only projection. The confirmation ticket holds B0's
// exact state-bound preview, not a freshly minted one at confirmation time.
type ResidentOrderDelivery struct {
	owner    *State
	progress *ResidentOrderProgress
	quote    ResidentOrderQuote
	ticket   *EconomyTicket
}

func (d *ResidentOrderDelivery) Quote() ResidentOrderQuote {
	if d == nil {
		return ResidentOrderQuote{}
	}
	q := d.quote
	q.Offer = residentOrderCopyOffer(q.Offer)
	q.Have = slices.Clone(q.Have)
	return q
}
func (d *ResidentOrderDelivery) Cancel() {
	if d != nil {
		d.ticket.Cancel()
	}
}

func (s *State) residentDeliveryQuote(id string, w *residentOrderEconomyWallet) (ResidentOrderQuote, string) {
	if s == nil || s.Economy == nil || s.Economy.ResidentOrders == nil {
		return ResidentOrderQuote{}, "Chưa có đơn cư dân."
	}
	p := s.Economy.ResidentOrders
	if p.validate(s.EconomyClock().DawnDay, s) != nil {
		return ResidentOrderQuote{}, "Dữ liệu đơn chưa hợp lệ; không giao dịch."
	}
	q, ok := p.Book.Quote(id, s.EconomyClock().DawnDay, s.residentOrderDeliveryAt(id), w, s)
	if !ok {
		return q, "Đơn đã đổi; hãy xem bảng lại."
	}
	if q.Offer.Fulfilled {
		return q, "Đã hoàn thành đơn này."
	}
	if !s.residentOrderDeliveryAt(id) {
		if q.Offer.TemplateID == "hoa-omelette" {
			return q, "Đến Chợ Nông Sản hoặc bếp quán trọ để giao món."
		}
		return q, "Đến trước Chợ Nông Sản để giao đơn."
	}
	for i, n := range q.Offer.Needs {
		if q.Have[i] < n.Quantity {
			return q, "Chưa đủ món trong túi; hàng trong giỏ không được lấy."
		}
	}
	if q.Ready {
		return q, "Có thể giao ngay."
	}
	switch w.err {
	case ErrEconomyCapacity:
		return q, "Túi không đủ chỗ nhận thưởng."
	case ErrEconomyFunds:
		return q, "Ví không thể nhận thêm xu."
	default:
		return q, "Chưa thể giao; kiểm tra lại."
	}
}
func (s *State) QuoteResidentDelivery(id string) (ResidentOrderQuote, string) {
	return s.residentDeliveryQuote(id, &residentOrderEconomyWallet{s: s})
}
func (s *State) BeginResidentDelivery(id string) *ResidentOrderDelivery {
	ticket, _ := s.BeginResidentDeliveryChecked(id)
	return ticket
}

// BeginResidentDeliveryChecked exposes the same state-owned ticket with typed
// errors for the server adapter; no localized UI copy is used as a status.
func (s *State) BeginResidentDeliveryChecked(id string) (*ResidentOrderDelivery, error) {
	w := &residentOrderEconomyWallet{s: s, capture: true}
	q, _ := s.residentDeliveryQuote(id, w)
	if !q.Ready || w.ticket == nil {
		if w.err != nil {
			return nil, w.err
		}
		return nil, ErrResidentOrderStale
	}
	return &ResidentOrderDelivery{owner: s, progress: s.Economy.ResidentOrders, quote: q, ticket: w.ticket}, nil
}

// After the B0 commit, Fulfill marks the durable offer in the same synchronous
// update before the event escapes. No fallible action or save between them.
func (s *State) CommitResidentDelivery(d *ResidentOrderDelivery) (EconomyEvent, error) {
	if d == nil {
		return EconomyEvent{}, ErrResidentOrderStale
	}
	defer d.Cancel()
	if s == nil || s != d.owner || s.Economy == nil || s.Economy.ResidentOrders != d.progress {
		return EconomyEvent{}, ErrResidentOrderStale
	}
	w := &residentOrderEconomyWallet{s: s, ticket: d.ticket}
	fulfilled, ok := d.progress.Book.Fulfill(d.quote, s.EconomyClock().DawnDay, s.residentOrderDeliveryAt(d.quote.Offer.ID), w, s)
	if !ok {
		return EconomyEvent{}, ErrResidentOrderStale
	}
	if d.quote.Offer.ResidentID == KitchenChef && (chefRestaurantOffer(d.quote.Offer.TemplateID) || d.quote.Offer.TemplateID == "hoa-fruit") && d.progress.ChefOrders < 2 {
		d.progress.ChefOrders++
	}
	s.applyAffinityOrder(fulfilled, w.event)
	return w.event, nil
}
